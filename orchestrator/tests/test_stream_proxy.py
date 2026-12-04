from __future__ import annotations

import asyncio
import json
import threading
import time

import httpx
import pytest
import websockets
from fastapi.testclient import TestClient
from starlette.websockets import WebSocketDisconnect

from orchestrator.config import Settings
from orchestrator.stream_proxy import create_proxy


def make_settings(tmp_path, **overrides) -> Settings:
    base = {
        "tls_enabled": False,
        "port": 8787,
        "stream_port": 8088,
        "stream_tunnel_port": 18080,
        "stream_target_file": tmp_path / "stream-target.json",
    }
    base.update(overrides)
    return Settings(**base)


def make_client(handler) -> httpx.AsyncClient:
    return httpx.AsyncClient(transport=httpx.MockTransport(handler), verify=False)


def write_target(tmp_path, port: int, scheme: str = "http") -> None:
    (tmp_path / "stream-target.json").write_text(
        json.dumps({"scheme": scheme, "host": "127.0.0.1", "port": port})
    )


def test_api_status_do_orquestrador_com_cache_control(tmp_path):
    seen: list[httpx.Request] = []

    def handler(request: httpx.Request) -> httpx.Response:
        seen.append(request)
        return httpx.Response(200, json={"stage": "READY", "progress": 100})

    settings = make_settings(tmp_path)
    app = create_proxy(settings=settings, client=make_client(handler))

    with TestClient(app) as client:
        resp = client.get("/api/status?full=1")

    assert resp.status_code == 200
    assert resp.json()["stage"] == "READY"
    assert resp.headers["cache-control"].startswith("no-cache")
    assert len(seen) == 1
    assert str(seen[0].url) == "http://127.0.0.1:8787/api/status?full=1"


def test_post_session_start_repassa_json(tmp_path):
    seen: list[httpx.Request] = []

    def handler(request: httpx.Request) -> httpx.Response:
        seen.append(request)
        return httpx.Response(200, json={"stage": "SEARCHING"})

    settings = make_settings(tmp_path)
    app = create_proxy(settings=settings, client=make_client(handler))

    with TestClient(app) as client:
        resp = client.post("/api/session/start", json={"region": "BR"})

    assert resp.status_code == 200
    assert seen[0].method == "POST"
    assert json.loads(seen[0].content) == {"region": "BR"}


def test_api_qr_png_e_encaminhado_ao_orquestrador(tmp_path):
    def handler(request: httpx.Request) -> httpx.Response:
        assert request.url.path == "/api/qr.png"
        return httpx.Response(200, content=b"\x89PNG\r\n\x1a\nfake", headers={"content-type": "image/png"})

    settings = make_settings(tmp_path)
    app = create_proxy(settings=settings, client=make_client(handler))

    with TestClient(app) as client:
        resp = client.get("/api/qr.png")

    assert resp.status_code == 200
    assert resp.content.startswith(b"\x89PNG")


def test_forward_selkies_http_para_tunel(tmp_path):
    seen: list[httpx.Request] = []

    def handler(request: httpx.Request) -> httpx.Response:
        seen.append(request)
        return httpx.Response(200, content=b"<html>selkies</html>", headers={"content-type": "text/html"})

    write_target(tmp_path, 19090)
    settings = make_settings(tmp_path)
    app = create_proxy(settings=settings, client=make_client(handler))

    with TestClient(app) as client:
        resp = client.get("/index.html?x=1", headers={"X-Game-Jota": "1"})

    assert resp.status_code == 200
    assert resp.content == b"<html>selkies</html>"
    assert str(seen[0].url) == "http://127.0.0.1:19090/index.html?x=1"
    # cabeçalhos do cliente (menos os hop-by-hop) são repassados
    assert seen[0].headers.get("x-game-jota") == "1"


def test_api_do_selkies_vai_para_o_tunel_e_do_jota_para_o_orquestrador(tmp_path):
    seen: list[httpx.Request] = []

    def handler(request: httpx.Request) -> httpx.Response:
        seen.append(request)
        return httpx.Response(200, content=b"ok")

    write_target(tmp_path, 19090)
    settings = make_settings(tmp_path)
    app = create_proxy(settings=settings, client=make_client(handler))

    with TestClient(app) as client:
        assert client.get("/api/apps?x=1").status_code == 200
        assert client.post("/api/session/heartbeat").status_code == 200
        assert client.get("/api/session/status").status_code == 200

    urls = [str(r.url) for r in seen]
    # Selkies: apps/clipboard/uploads -> túnel loopback
    assert urls[0] == "http://127.0.0.1:19090/api/apps?x=1"
    # Orquestrador: sessão/heartbeat/status
    assert urls[1] == "http://127.0.0.1:8787/api/session/heartbeat"
    assert urls[2] == "http://127.0.0.1:8787/api/session/status"


def test_target_nao_loopback_e_ignorado(tmp_path):
    seen: list[httpx.Request] = []

    def handler(request: httpx.Request) -> httpx.Response:
        seen.append(request)
        return httpx.Response(200, content=b"ok")

    (tmp_path / "stream-target.json").write_text(
        json.dumps({"scheme": "http", "host": "10.0.0.5", "port": 19090})
    )
    settings = make_settings(tmp_path)
    app = create_proxy(settings=settings, client=make_client(handler))

    with TestClient(app) as client:
        resp = client.get("/")

    assert resp.status_code == 200
    # fallback seguro: loopback + porta do túnel configurada
    assert str(seen[0].url) == "http://127.0.0.1:18080/"


def test_upstream_indisponivel_devolve_503(tmp_path):
    def handler(request: httpx.Request) -> httpx.Response:
        raise httpx.ConnectError("túnel fora")

    settings = make_settings(tmp_path)
    app = create_proxy(settings=settings, client=make_client(handler))

    with TestClient(app) as client:
        api = client.get("/api/status")
        stream = client.get("/")

    assert api.status_code == 503
    assert api.json()["error"] == "orchestrator_unavailable"
    assert stream.status_code == 503


def test_health_mostra_alvo(tmp_path):
    write_target(tmp_path, 19090)
    settings = make_settings(tmp_path)
    app = create_proxy(settings=settings, client=make_client(lambda r: httpx.Response(200)))

    with TestClient(app) as client:
        data = client.get("/health").json()

    assert data["ok"] is True
    assert data["service"] == "game-jota-stream-proxy"
    assert data["stream_target"] == "http://127.0.0.1:19090"


class _WsEchoServer:
    """Servidor WebSocket de echo em thread própria (upstream do proxy)."""

    def __init__(self) -> None:
        self.loop = asyncio.new_event_loop()
        self.server = None
        self.port: int | None = None
        self.ready = threading.Event()
        self.thread = threading.Thread(target=self._run, daemon=True)

    def _run(self) -> None:
        asyncio.set_event_loop(self.loop)
        self.loop.run_until_complete(self._start())
        self.loop.run_forever()

    async def _start(self) -> None:
        async def handler(websocket) -> None:
            async for message in websocket:
                await websocket.send(message)

        self.server = await websockets.serve(handler, "127.0.0.1", 0)
        self.port = self.server.sockets[0].getsockname()[1]
        self.ready.set()

    def __enter__(self):
        self.thread.start()
        assert self.ready.wait(5), "echo server não subiu"
        for _ in range(50):
            if self.port:
                break
            time.sleep(0.02)
        return self

    def __exit__(self, *_exc) -> None:
        if self.server is None:
            return

        async def _stop() -> None:
            self.server.close()
            await self.server.wait_closed()
            self.loop.stop()

        asyncio.run_coroutine_threadsafe(_stop(), self.loop)
        self.thread.join(timeout=5)


def test_websocket_forward_selkies(tmp_path):
    with _WsEchoServer() as echo:
        write_target(tmp_path, int(echo.port))
        settings = make_settings(tmp_path)
        app = create_proxy(settings=settings, client=make_client(lambda r: httpx.Response(200)))

        with TestClient(app) as client:
            with client.websocket_connect("/ws") as ws:
                ws.send_text("ola selkies")
                assert ws.receive_text() == "ola selkies"
                ws.send_bytes(b"\x00\x01\x02")
                assert ws.receive_bytes() == b"\x00\x01\x02"


def test_websocket_sem_upstream_fecha_1011(tmp_path):
    write_target(tmp_path, 19099)  # ninguém escutando
    settings = make_settings(tmp_path)
    app = create_proxy(settings=settings, client=make_client(lambda r: httpx.Response(200)))

    with TestClient(app) as client:
        with pytest.raises(WebSocketDisconnect) as exc:
            with client.websocket_connect("/ws") as ws:
                ws.receive_text()
        assert exc.value.code == 1011
