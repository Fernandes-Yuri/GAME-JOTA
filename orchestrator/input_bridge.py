from __future__ import annotations

import asyncio
import logging
import re
from typing import Optional

logger = logging.getLogger("game-jota.input")

ALLOWED_KEYS = (
    set("abcdefghijklmnopqrstuvwxyz")
    | set("0123456789")
    | {
        "space", "Shift_L", "Shift_R", "Control_L", "Alt_L", "Escape",
        "Return", "Tab", "BackSpace", "Up", "Down", "Left", "Right",
    }
)

REMOTE_RECEIVER_SCRIPT = (
    "export DISPLAY=:20; "
    "xdotool mousemove 960 540 >/dev/null 2>&1 || true; "
    "while IFS= read -r line; do "
    "  cmd=${line%% *}; rest=${line#* }; "
    "  case \"$cmd\" in "
    "    KD) xdotool keydown -- \"$rest\" >/dev/null 2>&1 ;; "
    "    KU) xdotool keyup -- \"$rest\" >/dev/null 2>&1 ;; "
    "    MM) read -r dx dy <<EOF\n$rest\nEOF\n xdotool mousemove_relative -- \"$dx\" \"$dy\" >/dev/null 2>&1 ;; "
    "    MD) xdotool mousedown \"$rest\" >/dev/null 2>&1 ;; "
    "    MU) xdotool mouseup \"$rest\" >/dev/null 2>&1 ;; "
    "    TXT) xdotool type --delay 12 -- \"$rest\" >/dev/null 2>&1 ;; "
    "    HUB) xdotool key --clearmodifiers alt+F4 >/dev/null 2>&1 || true; "
    "         sleep 0.2; wmctrl -a 'GAME-JOTA Console' >/dev/null 2>&1 || true ;; "
    "  esac; "
    "done"
)


class InputBridge:
    """Persistent single-channel SSH input bridge from jota to remote GPU DISPLAY=:20."""

    def __init__(self, ssh_key: str, mock_mode: bool = False, vm_mode: bool = False) -> None:
        self.ssh_key = ssh_key
        self.mock_mode = mock_mode
        self.vm_mode = vm_mode
        self._proc: Optional[asyncio.subprocess.Process] = None
        self._lock = asyncio.Lock()
        self.events_processed: int = 0
        self.last_event: str = ""

    @property
    def connected(self) -> bool:
        if self.mock_mode:
            return True
        return self._proc is not None and self._proc.returncode is None

    async def connect(self, ssh_host: str, ssh_port: int) -> None:
        await self.close()
        if self.mock_mode:
            logger.info("InputBridge started in mock mode")
            return
        remote_cmd = (
            f"docker exec -i game-jota-desktop bash -c {REMOTE_RECEIVER_SCRIPT!r}"
            if self.vm_mode
            else REMOTE_RECEIVER_SCRIPT
        )
        self._proc = await asyncio.create_subprocess_exec(
            "ssh",
            "-i",
            self.ssh_key,
            "-o",
            "StrictHostKeyChecking=no",
            "-o",
            "UserKnownHostsFile=/dev/null",
            "-o",
            "ServerAliveInterval=15",
            "-o",
            "ServerAliveCountMax=3",
            "-p",
            str(ssh_port),
            f"root@{ssh_host}",
            remote_cmd,
            stdin=asyncio.subprocess.PIPE,
            stdout=asyncio.subprocess.DEVNULL,
            stderr=asyncio.subprocess.DEVNULL,
        )
        logger.info("InputBridge SSH channel opened to %s:%s", ssh_host, ssh_port)

    async def close(self) -> None:
        if self._proc is not None:
            try:
                if self._proc.stdin and not self._proc.stdin.is_closing():
                    self._proc.stdin.close()
                self._proc.terminate()
                await asyncio.wait_for(self._proc.wait(), timeout=3)
            except Exception:
                try:
                    self._proc.kill()
                except Exception:
                    pass
            finally:
                self._proc = None

    def _format_command(self, payload: dict) -> Optional[str]:
        ev_type = str(payload.get("type") or "")
        if ev_type == "key":
            key = str(payload.get("key") or "")
            pressed = bool(payload.get("pressed"))
            if key not in ALLOWED_KEYS:
                return None
            return f"{'KD' if pressed else 'KU'} {key}"
        if ev_type == "mouse_move":
            try:
                dx = max(-200, min(200, int(round(float(payload.get("dx", 0))))))
                dy = max(-200, min(200, int(round(float(payload.get("dy", 0))))))
            except (TypeError, ValueError):
                return None
            if dx == 0 and dy == 0:
                return None
            return f"MM {dx} {dy}"
        if ev_type == "mouse_btn":
            btn = str(payload.get("button") or "1")
            if btn not in ("1", "2", "3"):
                return None
            pressed = bool(payload.get("pressed"))
            return f"{'MD' if pressed else 'MU'} {btn}"
        if ev_type == "text":
            text = str(payload.get("text") or "")[:120]
            # Strip control chars / newlines to prevent shell line injection
            clean = re.sub(r"[\r\n\x00-\x1f\x7f]", "", text)
            if not clean:
                return None
            return f"TXT {clean}"
        if ev_type == "hub":
            return "HUB"
        return None

    async def send_event(self, payload: dict) -> bool:
        cmd = self._format_command(payload)
        if not cmd:
            return False
        self.events_processed += 1
        self.last_event = cmd
        if self.mock_mode:
            return True
        if not self.connected or self._proc is None or self._proc.stdin is None:
            return False
        async with self._lock:
            try:
                self._proc.stdin.write((cmd + "\n").encode("utf-8"))
                await self._proc.stdin.drain()
                return True
            except Exception as exc:
                logger.warning("InputBridge write failed: %s", exc)
                return False
