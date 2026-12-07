#!/usr/bin/env python3
"""Standalone GAME-JOTA controller server for FydeOS / Linux (stdlib only).

Serves the existing `pwa-controller/` static UI over HTTP and accepts
WebSocket input events on `/ws/controller`, injecting them directly into
Linux `/dev/uinput` as a virtual USB keyboard + mouse.

Zero third-party dependencies so it runs out of the box on FydeOS/ChromeOS.
"""
from __future__ import annotations

import argparse
import asyncio
import base64
import fcntl
import hashlib
import json
import logging
import mimetypes
import os
import struct
import time
from pathlib import Path
from typing import Dict, Optional, Set, Tuple
from urllib.parse import parse_qs, urlparse

logger = logging.getLogger("game-jota.fydeos")

# Linux input-event-codes.h constants
EV_SYN = 0x00
EV_KEY = 0x01
EV_REL = 0x02

SYN_REPORT = 0x00
REL_X = 0x00
REL_Y = 0x01

BTN_LEFT = 0x110
BTN_RIGHT = 0x111
BTN_MIDDLE = 0x112

# Linux uinput ioctl numbers (x86_64 / arm64 generic)
UI_DEV_CREATE = 0x5501
UI_DEV_DESTROY = 0x5502
UI_SET_EVBIT = 0x40045564
UI_SET_KEYBIT = 0x40045565
UI_SET_RELBIT = 0x40045566
BUS_USB = 0x03

WS_GUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

# Mapping from GAME-JOTA xdotool key names (controller.js contract) -> Linux KEY_*
KEY_MAP: Dict[str, int] = {
    "Escape": 1,
    "1": 2, "2": 3, "3": 4, "4": 5, "5": 6,
    "6": 7, "7": 8, "8": 9, "9": 10, "0": 11,
    "BackSpace": 14,
    "Tab": 15,
    "q": 16, "w": 17, "e": 18, "r": 19, "t": 20,
    "y": 21, "u": 22, "i": 23, "o": 24, "p": 25,
    "Return": 28,
    "Control_L": 29,
    "a": 30, "s": 31, "d": 32, "f": 33, "g": 34,
    "h": 35, "j": 36, "k": 37, "l": 38,
    "Shift_L": 42,
    "z": 44, "x": 45, "c": 46, "v": 47, "b": 48, "n": 49, "m": 50,
    "Shift_R": 54,
    "Alt_L": 56,
    "space": 57,
    "Up": 103,
    "Left": 105,
    "Right": 106,
    "Down": 108,
}

# Mapping from GAME-JOTA mouse button string -> Linux BTN_*
MOUSE_BTN_MAP: Dict[str, int] = {
    "1": BTN_LEFT,
    "2": BTN_MIDDLE,
    "3": BTN_RIGHT,
}


class UInputDevice:
    """Pure-Python /dev/uinput virtual keyboard + mouse (or mock)."""

    def __init__(self, mock: bool = False, device_name: str = "GAME-JOTA Virtual Controller") -> None:
        self.mock = mock
        self.device_name = device_name
        self._fd: Optional[int] = None
        self.held_keys: Set[int] = set()
        self.held_buttons: Set[int] = set()
        self.events_log: list[Tuple[int, int, int]] = []

    def open(self) -> None:
        if self.mock:
            return
        fd = os.open("/dev/uinput", os.O_WRONLY | os.O_NONBLOCK)
        try:
            fcntl.ioctl(fd, UI_SET_EVBIT, EV_SYN)
            fcntl.ioctl(fd, UI_SET_EVBIT, EV_KEY)
            fcntl.ioctl(fd, UI_SET_EVBIT, EV_REL)

            for code in KEY_MAP.values():
                fcntl.ioctl(fd, UI_SET_KEYBIT, code)
            for btn in MOUSE_BTN_MAP.values():
                fcntl.ioctl(fd, UI_SET_KEYBIT, btn)

            fcntl.ioctl(fd, UI_SET_RELBIT, REL_X)
            fcntl.ioctl(fd, UI_SET_RELBIT, REL_Y)

            name_bytes = self.device_name.encode("utf-8")[:79]
            uinput_user_dev = struct.pack(
                "80sHHHHI256i",
                name_bytes,
                BUS_USB,
                0x1234,
                0x5678,
                1,
                0,
                *([0] * 256),
            )
            os.write(fd, uinput_user_dev)
            fcntl.ioctl(fd, UI_DEV_CREATE)
            self._fd = fd
            logger.info("Virtual uinput device '%s' created", self.device_name)
        except Exception:
            os.close(fd)
            raise

    def close(self) -> None:
        self.release_all()
        if self._fd is not None:
            try:
                fcntl.ioctl(self._fd, UI_DEV_DESTROY)
            except Exception:
                pass
            try:
                os.close(self._fd)
            except Exception:
                pass
            self._fd = None

    def _emit(self, ev_type: int, code: int, value: int) -> None:
        if self.mock:
            self.events_log.append((ev_type, code, value))
            return
        if self._fd is None:
            return
        now = time.time()
        sec = int(now)
        usec = int((now - sec) * 1_000_000)
        os.write(self._fd, struct.pack("qqHHi", sec, usec, ev_type, code, value))

    def _syn(self) -> None:
        self._emit(EV_SYN, SYN_REPORT, 0)

    def send_key(self, key_name: str, pressed: bool) -> bool:
        code = KEY_MAP.get(key_name)
        if code is None:
            return False
        if pressed:
            self.held_keys.add(code)
        else:
            self.held_keys.discard(code)
        self._emit(EV_KEY, code, 1 if pressed else 0)
        self._syn()
        return True

    def send_mouse_move(self, dx: int, dy: int) -> bool:
        dx = max(-200, min(200, int(dx)))
        dy = max(-200, min(200, int(dy)))
        if dx == 0 and dy == 0:
            return False
        if dx != 0:
            self._emit(EV_REL, REL_X, dx)
        if dy != 0:
            self._emit(EV_REL, REL_Y, dy)
        self._syn()
        return True

    def send_mouse_btn(self, button: str, pressed: bool) -> bool:
        code = MOUSE_BTN_MAP.get(str(button))
        if code is None:
            return False
        if pressed:
            self.held_buttons.add(code)
        else:
            self.held_buttons.discard(code)
        self._emit(EV_KEY, code, 1 if pressed else 0)
        self._syn()
        return True

    def send_text(self, text: str) -> int:
        sent = 0
        for ch in text[:120]:
            if ch == " ":
                key_name = "space"
                need_shift = False
            elif "a" <= ch <= "z" or "0" <= ch <= "9":
                key_name = ch
                need_shift = False
            elif "A" <= ch <= "Z":
                key_name = ch.lower()
                need_shift = True
            else:
                continue
            if need_shift:
                self.send_key("Shift_L", True)
            self.send_key(key_name, True)
            self.send_key(key_name, False)
            if need_shift:
                self.send_key("Shift_L", False)
            sent += 1
        return sent

    def release_all(self) -> None:
        changed = False
        for code in list(self.held_keys):
            self._emit(EV_KEY, code, 0)
            changed = True
        self.held_keys.clear()
        for code in list(self.held_buttons):
            self._emit(EV_KEY, code, 0)
            changed = True
        self.held_buttons.clear()
        if changed:
            self._syn()


def build_ws_frame(payload: bytes, opcode: int = 0x1) -> bytes:
    header = bytearray([0x80 | opcode])
    length = len(payload)
    if length < 126:
        header.append(length)
    elif length < 65536:
        header.append(126)
        header.extend(struct.pack("!H", length))
    else:
        header.append(127)
        header.extend(struct.pack("!Q", length))
    return bytes(header) + payload


async def read_ws_frame(reader: asyncio.StreamReader) -> Optional[Tuple[int, bytes]]:
    try:
        head = await reader.readexactly(2)
    except (asyncio.IncompleteReadError, ConnectionError):
        return None
    b1, b2 = head[0], head[1]
    opcode = b1 & 0x0F
    masked = (b2 & 0x80) != 0
    length = b2 & 0x7F
    if length == 126:
        length = struct.unpack("!H", await reader.readexactly(2))[0]
    elif length == 127:
        length = struct.unpack("!Q", await reader.readexactly(8))[0]
    if length > 65536:
        return None
    mask_key = await reader.readexactly(4) if masked else b""
    data = await reader.readexactly(length)
    if masked:
        data = bytes(b ^ mask_key[i % 4] for i, b in enumerate(data))
    return opcode, data


class FydeOSControllerServer:
    def __init__(
        self,
        pwa_dir: Path,
        uinput: UInputDevice,
        token: str = "stilo",
        roblox_right_drag: bool = False,
    ) -> None:
        self.pwa_dir = pwa_dir.resolve()
        self.uinput = uinput
        self.token = token
        self.roblox_right_drag = roblox_right_drag
        self.started_at = time.monotonic()
        self.active_clients = 0
        self._right_drag_release_task: Optional[asyncio.Task] = None

    def handle_payload(self, payload: dict) -> Optional[dict]:
        ev_type = str(payload.get("type") or "")
        if ev_type == "ping":
            return {
                "type": "pong",
                "ts": payload.get("ts"),
                "elapsed_sec": int(time.monotonic() - self.started_at),
            }
        if ev_type == "key":
            key = str(payload.get("key") or "")
            pressed = bool(payload.get("pressed"))
            self.uinput.send_key(key, pressed)
            return None
        if ev_type == "mouse_move":
            try:
                dx = int(round(float(payload.get("dx", 0))))
                dy = int(round(float(payload.get("dy", 0))))
            except (TypeError, ValueError):
                return None
            if self.roblox_right_drag:
                if BTN_RIGHT not in self.uinput.held_buttons:
                    self.uinput.send_mouse_btn("3", True)
                self._schedule_right_drag_release()
            self.uinput.send_mouse_move(dx, dy)
            return None
        if ev_type == "mouse_btn":
            btn = str(payload.get("button") or "1")
            pressed = bool(payload.get("pressed"))
            self.uinput.send_mouse_btn(btn, pressed)
            return None
        if ev_type == "text":
            self.uinput.send_text(str(payload.get("text") or ""))
            return None
        return None

    def _schedule_right_drag_release(self) -> None:
        if self._right_drag_release_task and not self._right_drag_release_task.done():
            self._right_drag_release_task.cancel()

        async def _release() -> None:
            await asyncio.sleep(0.18)
            if BTN_RIGHT in self.uinput.held_buttons:
                self.uinput.send_mouse_btn("3", False)

        try:
            loop = asyncio.get_running_loop()
            self._right_drag_release_task = loop.create_task(_release())
        except RuntimeError:
            pass

    async def handle_client(self, reader: asyncio.StreamReader, writer: asyncio.StreamWriter) -> None:
        try:
            raw_req = await asyncio.wait_for(reader.readuntil(b"\r\n\r\n"), timeout=10)
        except Exception:
            writer.close()
            return

        lines = raw_req.decode("iso-8859-1", errors="replace").split("\r\n")
        if not lines or " " not in lines[0]:
            writer.close()
            return
        parts = lines[0].split(" ")
        method, target = parts[0], parts[1]
        headers: Dict[str, str] = {}
        for line in lines[1:]:
            if ":" in line:
                k, v = line.split(":", 1)
                headers[k.strip().lower()] = v.strip()

        parsed = urlparse(target)
        path = parsed.path
        query = parse_qs(parsed.query)

        if headers.get("upgrade", "").lower() == "websocket" and path == "/ws/controller":
            await self._handle_ws(reader, writer, headers, query)
            return

        if method not in ("GET", "HEAD"):
            await self._send_http(writer, 405, "Method Not Allowed", b"Method Not Allowed")
            return

        if path == "/api/status":
            body = json.dumps({
                "state": "RUNNING",
                "mode": "fydeos_direct",
                "clients": self.active_clients,
            }).encode("utf-8")
            await self._send_http(writer, 200, "OK", body, "application/json")
            return

        # Auto-pair redirect so mobile browser connects without QR code
        if path in ("/", "/index.html", "/controller") and "token" not in query:
            loc = f"/?token={self.token}"
            resp = (
                f"HTTP/1.1 302 Found\r\n"
                f"Location: {loc}\r\n"
                f"Content-Length: 0\r\n"
                f"Connection: close\r\n\r\n"
            ).encode("ascii")
            writer.write(resp)
            await writer.drain()
            writer.close()
            return

        if path.startswith("/static/"):
            rel_path = path[len("/static/"):]
        else:
            rel_path = "index.html" if path in ("/", "/controller") else path.lstrip("/")
        file_path = (self.pwa_dir / rel_path).resolve()
        if not str(file_path).startswith(str(self.pwa_dir)) or not file_path.is_file():
            await self._send_http(writer, 404, "Not Found", b"Not Found")
            return

        ctype, _ = mimetypes.guess_type(str(file_path))
        data = file_path.read_bytes() if method == "GET" else b""
        await self._send_http(writer, 200, "OK", data, ctype or "application/octet-stream")

    async def _send_http(
        self,
        writer: asyncio.StreamWriter,
        status: int,
        reason: str,
        body: bytes,
        content_type: str = "text/plain; charset=utf-8",
    ) -> None:
        resp = (
            f"HTTP/1.1 {status} {reason}\r\n"
            f"Content-Type: {content_type}\r\n"
            f"Content-Length: {len(body)}\r\n"
            f"Cache-Control: no-cache\r\n"
            f"Connection: close\r\n\r\n"
        ).encode("ascii") + body
        writer.write(resp)
        await writer.drain()
        writer.close()

    async def _handle_ws(
        self,
        reader: asyncio.StreamReader,
        writer: asyncio.StreamWriter,
        headers: Dict[str, str],
        query: Dict[str, list[str]],
    ) -> None:
        req_token = (query.get("token") or [""])[0]
        if self.token and req_token and req_token != self.token:
            await self._send_http(writer, 403, "Forbidden", b"Invalid token")
            return
        ws_key = headers.get("sec-websocket-key", "")
        if not ws_key:
            await self._send_http(writer, 400, "Bad Request", b"Missing Sec-WebSocket-Key")
            return

        accept = base64.b64encode(
            hashlib.sha1((ws_key + WS_GUID).encode("ascii")).digest()
        ).decode("ascii")
        handshake = (
            "HTTP/1.1 101 Switching Protocols\r\n"
            "Upgrade: websocket\r\n"
            "Connection: Upgrade\r\n"
            f"Sec-WebSocket-Accept: {accept}\r\n\r\n"
        ).encode("ascii")
        writer.write(handshake)
        await writer.drain()

        self.active_clients += 1
        peer = writer.get_extra_info("peername")
        logger.info("Controller connected from %s (active=%d)", peer, self.active_clients)
        try:
            while True:
                frame = await read_ws_frame(reader)
                if frame is None:
                    break
                opcode, data = frame
                if opcode == 0x8:  # Close
                    break
                if opcode == 0x9:  # Ping
                    writer.write(build_ws_frame(data, opcode=0xA))
                    await writer.drain()
                    continue
                if opcode != 0x1:
                    continue
                try:
                    payload = json.loads(data.decode("utf-8"))
                except Exception:
                    continue
                if isinstance(payload, dict):
                    reply = self.handle_payload(payload)
                    if reply is not None:
                        writer.write(build_ws_frame(json.dumps(reply).encode("utf-8")))
                        await writer.drain()
        finally:
            self.active_clients = max(0, self.active_clients - 1)
            self.uinput.release_all()
            logger.info("Controller disconnected from %s (released held keys)", peer)
            try:
                writer.close()
            except Exception:
                pass


async def run_server(args: argparse.Namespace) -> None:
    uinput = UInputDevice(mock=args.mock)
    uinput.open()
    app = FydeOSControllerServer(
        pwa_dir=Path(args.pwa_dir),
        uinput=uinput,
        token=args.token,
        roblox_right_drag=args.roblox_right_drag,
    )
    server = await asyncio.start_server(app.handle_client, args.host, args.port)
    addrs = ", ".join(str(s.getsockname()) for s in (server.sockets or []))
    logger.info("GAME-JOTA FydeOS Controller listening on %s (pwa=%s, mock=%s)", addrs, args.pwa_dir, args.mock)
    try:
        async with server:
            await server.serve_forever()
    finally:
        uinput.close()


def main() -> None:
    logging.basicConfig(level=logging.INFO, format="[%(asctime)s] %(levelname)s %(message)s")
    default_pwa = Path(__file__).resolve().parent.parent / "pwa-controller"
    parser = argparse.ArgumentParser(description="GAME-JOTA direct controller server for FydeOS")
    parser.add_argument("--host", default="0.0.0.0")
    parser.add_argument("--port", type=int, default=8787)
    parser.add_argument("--pwa-dir", default=str(default_pwa))
    parser.add_argument("--token", default=os.environ.get("GAME_JOTA_TOKEN", "stilo"))
    parser.add_argument("--roblox-right-drag", action="store_true", help="Hold right mouse button while dragging camera pad")
    parser.add_argument("--mock", action="store_true", help="Run without /dev/uinput (for tests)")
    args = parser.parse_args()
    try:
        asyncio.run(run_server(args))
    except KeyboardInterrupt:
        pass


if __name__ == "__main__":
    main()
