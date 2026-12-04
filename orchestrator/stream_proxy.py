"""Proxy HTTP :8088 do GAME-JOTA — a única porta exposta na LAN para a TV.

Responsabilidades:

* Servir as APIs do orquestrador (``/api/status``, ``/api/qr.png``,
  ``/api/session/start|stop|...``) sobre HTTP simples — o ``com.amazon.webview``
  do Vega OS evita o certificado auto-assinado do HTTPS :8787.
* Encaminhar todo o resto (HTML, JS, WebSocket) para o Selkies que vive atrás
  do túnel SSH em ``127.0.0.1:18080``. Vídeo/áudio WebRTC/WebSockets passam
  integralmente pelo túnel já existente (o ``jota`` não renderiza 3D).
* Nunca abrir a porta 8080 do Selkies na internet: o alvo vem de
  ``stream-target.json`` escrito pelo ``SessionManager`` e só aceita loopback.
"""

from __future__ import annotations

import asyncio
import json
import logging
import ssl
from contextlib import asynccontextmanager
from typing import Optional

import httpx
import websockets
from fastapi import FastAPI, Request, WebSocket, WebSocketDisconnect
from fastapi.responses import JSONResponse, Response

from orchestrator.config import Settings, load_settings

logger = logging.getLogger("game-jota.proxy")

_HOP_BY_HOP = {
    "connection",
    "keep-alive",
    "proxy-authenticate",
    "proxy-authorization",
    "te",
    "trailers",
    "transfer-encoding",
    "upgrade",
}
_SKIP_REQUEST_HEADERS = _HOP_BY_HOP | {"host", "accept-encoding", "content-length"}
_SKIP_RESPONSE_HEADERS = _HOP_BY_HOP | {"content-length", "content-encoding"}
_LOOPBACK = {"127.0.0.1", "localhost", "::1"}

# Só estas rotas /api/* pertencem ao orquestrador. O Selkies também usa
# /api/<display>/signaling/ e /api/apps etc. — as demais vão para o túnel.
_ORCHESTRATOR_API_EXACT = {
    "/api/status",
    "/api/account",
    "/api/offers",
    "/api/qr.svg",
    "/api/qr.png",
}
_ORCHESTRATOR_API_PREFIXES = ("/api/session/",)


def _is_orchestrator_api(path: str) -> bool:
    return path in _ORCHESTRATOR_API_EXACT or any(
        path.startswith(prefix) for prefix in _ORCHESTRATOR_API_PREFIXES
    )


def _forward_request_headers(headers: httpx.Headers | dict) -> dict[str, str]:
    return {
        key: value
        for key, value in headers.items()
        if key.lower() not in _SKIP_REQUEST_HEADERS
    }


def _forward_response_headers(headers: httpx.Headers) -> dict[str, str]:
    return {
        key: value
        for key, value in headers.items()
        if key.lower() not in _SKIP_RESPONSE_HEADERS
    }


class StreamTarget:
    """Lê o alvo loopback publicado pelo orquestrador (nunca fala com a WAN)."""

    def __init__(self, settings: Settings) -> None:
        self.settings = settings

    def load(self) -> dict:
        fallback = {
            "scheme": "http",
            "host": "127.0.0.1",
            "port": self.settings.stream_tunnel_port,
        }
        try:
            raw = json.loads(self.settings.stream_target_file.read_text(encoding="utf-8"))
            if not isinstance(raw, dict):
                return fallback
            scheme = str(raw.get("scheme") or "http")
            host = str(raw.get("host") or "127.0.0.1")
            port = int(raw.get("port") or 0)
            if scheme not in ("http", "https") or port <= 0 or port > 65535:
                return fallback
            if host not in _LOOPBACK:
                logger.warning("stream-target com host não-loopback ignorado: %s", host)
                return fallback
            return {"scheme": scheme, "host": host, "port": port}
        except (OSError, ValueError, json.JSONDecodeError):
            return fallback


def create_proxy(
    settings: Optional[Settings] = None,
    client: Optional[httpx.AsyncClient] = None,
) -> FastAPI:
    cfg = settings or load_settings()
    owns_client = client is None
    http_client = client or httpx.AsyncClient(
        timeout=httpx.Timeout(60.0, connect=5.0),
        verify=False,  # certificado TLS local auto-assinado do orquestrador
        follow_redirects=False,
    )
    api_base = f"{'https' if cfg.tls_enabled else 'http'}://127.0.0.1:{cfg.port}"
    target = StreamTarget(cfg)

    @asynccontextmanager
    async def lifespan(_app: FastAPI):
        logger.info("Proxy :%s -> APIs %s e túnel Selkies loopback", cfg.stream_port, api_base)
        yield
        if owns_client:
            await http_client.aclose()

    app = FastAPI(title="GAME-JOTA Stream Proxy", version="0.1.0", lifespan=lifespan)
    app.state.settings = cfg
    app.state.stream_target = target

    # ------------------------------------------------------------------ health
    @app.get("/health")
    async def health() -> dict:
        tgt = target.load()
        return {
            "ok": True,
            "service": "game-jota-stream-proxy",
            "api": api_base,
            "stream_target": f"{tgt['scheme']}://{tgt['host']}:{tgt['port']}",
        }

    # -------------------------------------------------------------- APIs do jota
    async def _proxy(request: Request, upstream_url: str) -> Response | JSONResponse:
        try:
            upstream = await http_client.request(
                request.method,
                upstream_url,
                headers=_forward_request_headers(request.headers),
                content=await request.body(),
            )
        except (httpx.ConnectError, httpx.ConnectTimeout):
            return JSONResponse(
                {
                    "error": "orchestrator_unavailable",
                    "message": "Orquestrador do jota indisponível.",
                },
                status_code=503,
            )
        except httpx.TimeoutException:
            return JSONResponse(
                {"error": "orchestrator_timeout", "message": "Orquestrador demorou demais."},
                status_code=504,
            )

        headers = _forward_response_headers(upstream.headers)
        if request.url.path.startswith("/api/"):
            headers["Cache-Control"] = "no-cache, no-store, must-revalidate"
        return Response(
            content=upstream.content,
            status_code=upstream.status_code,
            headers=headers,
        )

    @app.api_route(
        "/api/{path:path}",
        methods=["GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"],
    )
    async def api_proxy(path: str, request: Request):
        full_path = f"/api/{path}"
        suffix = full_path
        if request.url.query:
            suffix += f"?{request.url.query}"
        if _is_orchestrator_api(full_path):
            return await _proxy(request, api_base + suffix)
        # APIs do próprio Selkies (apps, clipboard, uploads, …) seguem o túnel.
        tgt = target.load()
        return await _proxy(
            request, f"{tgt['scheme']}://{tgt['host']}:{tgt['port']}{suffix}"
        )

    # ----------------------------------------- Selkies (HTTP, atrás do túnel)
    @app.api_route(
        "/{path:path}",
        methods=["GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "HEAD"],
    )
    async def stream_proxy(path: str, request: Request):
        tgt = target.load()
        suffix = f"/{path}"
        if request.url.query:
            suffix += f"?{request.url.query}"
        try:
            return await _proxy(request, f"{tgt['scheme']}://{tgt['host']}:{tgt['port']}{suffix}")
        except (httpx.ConnectError, httpx.ConnectTimeout):
            return JSONResponse(
                {
                    "error": "stream_unavailable",
                    "message": "GPU/túnel não está pronta. Inicie a sessão pelo controle.",
                },
                status_code=503,
            )

    # ----------------------------------------------- Selkies (WebSocket bridge)
    @app.websocket("/{path:path}")
    async def websocket_proxy(websocket: WebSocket, path: str) -> None:
        tgt = target.load()
        ws_scheme = "wss" if tgt["scheme"] == "https" else "ws"
        suffix = f"/{path}"
        if websocket.url.query:
            suffix += f"?{websocket.url.query}"
        uri = f"{ws_scheme}://{tgt['host']}:{tgt['port']}{suffix}"
        subprotocols = websocket.scope.get("subprotocols") or []

        ssl_ctx = None
        if ws_scheme == "wss":
            ssl_ctx = ssl.create_default_context()
            ssl_ctx.check_hostname = False
            ssl_ctx.verify_mode = ssl.CERT_NONE

        try:
            upstream = await websockets.connect(
                uri,
                ssl=ssl_ctx,
                max_size=None,
                subprotocols=subprotocols or None,
                proxy=None,  # loopback direto, nunca via proxy do ambiente
                open_timeout=10,
                ping_interval=20,
                ping_timeout=20,
            )
        except Exception as exc:  # conexão recusada / tunnel fora
            logger.info("WS upstream indisponível (%s): %s", uri, type(exc).__name__)
            await websocket.accept()
            await websocket.close(code=1011, reason="stream upstream indisponível")
            return

        await websocket.accept(subprotocol=upstream.subprotocol)

        async def client_to_upstream() -> None:
            while True:
                message = await websocket.receive()
                if message["type"] == "websocket.disconnect":
                    return
                text = message.get("text")
                data = message.get("bytes")
                if text is not None:
                    await upstream.send(text)
                elif data is not None:
                    await upstream.send(data)

        async def upstream_to_client() -> None:
            async for message in upstream:
                if isinstance(message, bytes):
                    await websocket.send_bytes(message)
                else:
                    await websocket.send_text(message)

        tasks = [
            asyncio.create_task(client_to_upstream()),
            asyncio.create_task(upstream_to_client()),
        ]
        try:
            _done, pending = await asyncio.wait(
                tasks, return_when=asyncio.FIRST_COMPLETED
            )
            for task in pending:
                task.cancel()
        except WebSocketDisconnect:
            pass
        finally:
            for task in tasks:
                task.cancel()
            try:
                await upstream.close()
            except Exception:
                pass
            try:
                await websocket.close()
            except Exception:
                pass

    return app


app = create_proxy()
