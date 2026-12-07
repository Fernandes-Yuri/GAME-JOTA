from __future__ import annotations

import asyncio
import base64
import json
import os
import struct
import sys
from pathlib import Path

import pytest

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))

import server as fydeos_server  # noqa: E402


def _mask_ws_text(text: str) -> bytes:
    payload = text.encode("utf-8")
    mask = os.urandom(4)
    header = bytearray([0x81])
    length = len(payload)
    if length < 126:
        header.append(0x80 | length)
    else:
        header.append(0x80 | 126)
        header.extend(struct.pack("!H", length))
    header.extend(mask)
    masked = bytes(b ^ mask[i % 4] for i, b in enumerate(payload))
    return bytes(header) + masked


def test_uinput_key_mouse_and_release_all() -> None:
    dev = fydeos_server.UInputDevice(mock=True)
    dev.open()

    assert dev.send_key("w", True) is True
    assert dev.send_key("space", True) is True
    assert dev.send_key("InvalidKey", True) is False
    assert dev.send_mouse_move(15, -10) is True
    assert dev.send_mouse_btn("3", True) is True

    assert fydeos_server.KEY_MAP["w"] in dev.held_keys
    assert fydeos_server.BTN_RIGHT in dev.held_buttons

    dev.release_all()
    assert not dev.held_keys
    assert not dev.held_buttons
    # Ensure release events (value=0) were emitted for held keys/buttons
    assert (fydeos_server.EV_KEY, fydeos_server.KEY_MAP["w"], 0) in dev.events_log
    assert (fydeos_server.EV_KEY, fydeos_server.BTN_RIGHT, 0) in dev.events_log


def test_http_and_ws_end_to_end(tmp_path: Path) -> None:
    (tmp_path / "index.html").write_text("<h1>GAME-JOTA</h1>", encoding="utf-8")

    async def _run() -> None:
        dev = fydeos_server.UInputDevice(mock=True)
        dev.open()
        app = fydeos_server.FydeOSControllerServer(
            pwa_dir=tmp_path,
            uinput=dev,
            token="stilo",
            roblox_right_drag=True,
        )
        srv = await asyncio.start_server(app.handle_client, "127.0.0.1", 0)
        port = srv.sockets[0].getsockname()[1]

        try:
            # 1) GET / redirects to /?token=stilo
            r, w = await asyncio.open_connection("127.0.0.1", port)
            w.write(b"GET / HTTP/1.1\r\nHost: localhost\r\n\r\n")
            await w.drain()
            resp = await r.read()
            w.close()
            assert b"302 Found" in resp
            assert b"Location: /?token=stilo" in resp

            # 2) GET /?token=stilo serves index.html
            r, w = await asyncio.open_connection("127.0.0.1", port)
            w.write(b"GET /?token=stilo HTTP/1.1\r\nHost: localhost\r\n\r\n")
            await w.drain()
            resp = await r.read()
            w.close()
            assert b"200 OK" in resp
            assert b"<h1>GAME-JOTA</h1>" in resp

            # 3) WebSocket handshake + ping + key + mouse_move
            r, w = await asyncio.open_connection("127.0.0.1", port)
            ws_key = base64.b64encode(os.urandom(16)).decode("ascii")
            w.write(
                (
                    "GET /ws/controller?token=stilo HTTP/1.1\r\n"
                    "Host: localhost\r\n"
                    "Upgrade: websocket\r\n"
                    "Connection: Upgrade\r\n"
                    f"Sec-WebSocket-Key: {ws_key}\r\n"
                    "Sec-WebSocket-Version: 13\r\n\r\n"
                ).encode("ascii")
            )
            await w.drain()
            hs = await r.readuntil(b"\r\n\r\n")
            assert b"101 Switching Protocols" in hs

            w.write(_mask_ws_text(json.dumps({"type": "ping", "ts": 12345})))
            w.write(_mask_ws_text(json.dumps({"type": "key", "key": "w", "pressed": True})))
            w.write(_mask_ws_text(json.dumps({"type": "mouse_move", "dx": 12, "dy": -4})))
            await w.drain()

            frame = await fydeos_server.read_ws_frame(r)
            assert frame is not None
            opcode, data = frame
            assert opcode == 0x1
            msg = json.loads(data.decode("utf-8"))
            assert msg["type"] == "pong"
            assert msg["ts"] == 12345

            # Give event loop a tick to process key + mouse_move
            await asyncio.sleep(0.05)
            assert (fydeos_server.EV_KEY, fydeos_server.KEY_MAP["w"], 1) in dev.events_log
            assert (fydeos_server.EV_KEY, fydeos_server.BTN_RIGHT, 1) in dev.events_log
            assert (fydeos_server.EV_REL, fydeos_server.REL_X, 12) in dev.events_log

            # Disconnect should release held keys/buttons
            w.close()
            await asyncio.sleep(0.05)
            assert not dev.held_keys
            assert not dev.held_buttons
        finally:
            srv.close()
            await srv.wait_closed()

    asyncio.run(_run())
