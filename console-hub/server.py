#!/usr/bin/env python3
from __future__ import annotations

import json
import mimetypes
import os
import subprocess
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import urlparse

HUB_ROOT = Path(__file__).resolve().parent
LIBRARY_ROOT = Path(os.getenv("GAME_JOTA_LIBRARY_ROOT", "/mnt/game-jota")).resolve()
HOST = os.getenv("GAME_JOTA_HUB_HOST", "127.0.0.1")
PORT = int(os.getenv("GAME_JOTA_HUB_PORT", "8090"))

SYSTEMS = {
    "psp": {"extensions": {".iso", ".cso", ".pbp"}, "command": ["ppsspp", "--fullscreen"]},
    "ps2": {"extensions": {".iso", ".bin", ".chd"}, "command": ["pcsx2", "-fullscreen", "-batch"]},
    "ps3": {"extensions": {".iso", ".pkg", ".self", ".elf"}, "command": ["rpcs3", "--no-gui"]},
}

APPS = {
    "poki": ["google-chrome-stable", "--start-fullscreen", "https://poki.com/br"],
    "crazygames": ["google-chrome-stable", "--start-fullscreen", "https://www.crazygames.com.br"],
    "kogama": ["google-chrome-stable", "--start-fullscreen", "https://www.kogama.com"],
    "supertuxkart": ["supertuxkart", "--fullscreen"],
    "luanti": ["luanti", "--go"],
}


def library_items() -> list[dict[str, str]]:
    items: list[dict[str, str]] = []
    for system, settings in SYSTEMS.items():
        root = LIBRARY_ROOT / "roms" / system
        if not root.is_dir():
            continue
        for path in sorted(root.rglob("*"), key=lambda value: value.name.casefold()):
            if path.is_file() and path.suffix.casefold() in settings["extensions"]:
                items.append({
                    "id": f"{system}:{path.relative_to(root)}",
                    "name": path.stem.replace("_", " ").replace("-", " "),
                    "system": system.upper(),
                })
    return items


def safe_game_command(game_id: str) -> list[str]:
    system, separator, relative = game_id.partition(":")
    if not separator or system not in SYSTEMS:
        raise ValueError("jogo inválido")
    root = (LIBRARY_ROOT / "roms" / system).resolve()
    path = (root / relative).resolve()
    if root not in path.parents or not path.is_file():
        raise ValueError("arquivo fora da biblioteca")
    if path.suffix.casefold() not in SYSTEMS[system]["extensions"]:
        raise ValueError("formato não permitido")
    return [*SYSTEMS[system]["command"], str(path)]


def launch(command: list[str]) -> None:
    env = dict(os.environ)
    env.setdefault("DISPLAY", ":20")
    subprocess.Popen(
        command,
        stdin=subprocess.DEVNULL,
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
        start_new_session=True,
        env=env,
    )


class Handler(SimpleHTTPRequestHandler):
    def __init__(self, *args, **kwargs):
        super().__init__(*args, directory=str(HUB_ROOT), **kwargs)

    def send_json(self, status: int, payload: object) -> None:
        data = json.dumps(payload, ensure_ascii=False).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(data)))
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self) -> None:
        path = urlparse(self.path).path
        if path == "/api/health":
            self.send_json(200, {"ok": True})
            return
        if path == "/api/library":
            self.send_json(200, {"games": library_items()})
            return
        super().do_GET()

    def do_POST(self) -> None:
        path = urlparse(self.path).path
        try:
            length = min(int(self.headers.get("Content-Length", "0")), 4096)
            body = json.loads(self.rfile.read(length) or b"{}")
            if path == "/api/launch/app":
                command = APPS[str(body.get("id", ""))]
            elif path == "/api/launch/game":
                command = safe_game_command(str(body.get("id", "")))
            else:
                self.send_json(404, {"error": "rota não encontrada"})
                return
            launch(command)
            self.send_json(202, {"ok": True})
        except (KeyError, ValueError, json.JSONDecodeError) as exc:
            self.send_json(400, {"error": str(exc)})

    def log_message(self, _format: str, *_args: object) -> None:
        return


if __name__ == "__main__":
    mimetypes.add_type("text/javascript", ".js")
    ThreadingHTTPServer((HOST, PORT), Handler).serve_forever()
