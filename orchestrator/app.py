from __future__ import annotations

import base64
import io
import logging
from contextlib import asynccontextmanager
from typing import Optional

import qrcode
import qrcode.image.svg
from qrcode.image.pil import PilImage
from fastapi import FastAPI, HTTPException, Query, Request, WebSocket, WebSocketDisconnect
from fastapi.responses import FileResponse, JSONResponse, Response
from fastapi.staticfiles import StaticFiles
from pydantic import BaseModel

from orchestrator.config import Settings, load_settings
from orchestrator.providers.base import CloudProvider
from orchestrator.providers.mock import MockProvider
from orchestrator.providers.vastai import VastAIProvider
from orchestrator.session_manager import SessionManager

logging.basicConfig(level=logging.INFO, format="%(asctime)s [%(levelname)s] %(name)s: %(message)s")


class StartRequest(BaseModel):
    region: Optional[str] = None
    max_dph: Optional[float] = None


def build_provider(settings: Settings) -> CloudProvider:
    if settings.mock_mode or settings.provider == "mock":
        return MockProvider()
    return VastAIProvider(settings)


def create_app(
    settings: Optional[Settings] = None,
    provider: Optional[CloudProvider] = None,
) -> FastAPI:
    cfg = settings or load_settings()
    prov = provider or build_provider(cfg)
    manager = SessionManager(cfg, prov)

    @asynccontextmanager
    async def lifespan(_app: FastAPI):
        await manager.startup_sweep()
        manager.start_watchdog()
        yield
        await manager.stop_watchdog()

    app = FastAPI(title="GAME-JOTA Orchestrator", version="0.2.0", lifespan=lifespan)
    app.state.manager = manager
    app.state.settings = cfg

    if cfg.pwa_dir.exists():
        app.mount("/static", StaticFiles(directory=str(cfg.pwa_dir)), name="static")

    @app.get("/health")
    async def health():
        return {"ok": True, "provider": prov.name, "stage": manager.state.stage}

    @app.get("/")
    async def standby_page():
        page = cfg.pwa_dir / "standby.html"
        if not page.exists():
            raise HTTPException(status_code=404, detail="standby.html not found")
        return FileResponse(str(page))

    @app.get("/controller")
    async def controller_page():
        page = cfg.pwa_dir / "index.html"
        if not page.exists():
            raise HTTPException(status_code=404, detail="controller index.html not found")
        html = page.read_text(encoding="utf-8")
        icon = cfg.pwa_dir / "apple-touch-icon.png"
        if icon.exists():
            b64 = base64.b64encode(icon.read_bytes()).decode("ascii")
            html = html.replace(
                'href="/static/apple-touch-icon.png?v=3"',
                f'href="data:image/png;base64,{b64}"',
            )
        return Response(
            content=html,
            media_type="text/html; charset=utf-8",
            headers={"Cache-Control": "no-cache, no-store, must-revalidate"},
        )

    @app.get("/apple-touch-icon.png")
    @app.get("/apple-touch-icon-precomposed.png")
    async def apple_touch_icon():
        icon = cfg.pwa_dir / "apple-touch-icon.png"
        if not icon.exists():
            raise HTTPException(status_code=404, detail="apple-touch-icon.png not found")
        return FileResponse(str(icon), media_type="image/png", headers={"Cache-Control": "no-cache, must-revalidate"})

    @app.get("/manifest.webmanifest")
    async def manifest():
        mf = cfg.pwa_dir / "manifest.webmanifest"
        if not mf.exists():
            raise HTTPException(status_code=404, detail="manifest not found")
        return FileResponse(
            str(mf),
            media_type="application/manifest+json",
            headers={"Cache-Control": "no-cache, no-store, must-revalidate"},
        )

    @app.get("/api/status")
    async def api_status(request: Request):
        host = request.headers.get("host", "")
        return manager.snapshot(request_host=host)

    @app.get("/api/account")
    async def api_account():
        bal = await prov.get_balance()
        return {
            "provider": bal.provider,
            "credit_usd": bal.credit_usd,
            "active_count": bal.active_count,
        }

    @app.get("/api/offers")
    async def api_offers(region: Optional[str] = None, max_dph: Optional[float] = None):
        offers = await prov.search_offers(
            region=region or cfg.preferred_region,
            max_dph=max_dph or cfg.max_dph,
        )
        return {
            "provider": prov.name,
            "count": len(offers),
            "offers": [o.__dict__ for o in offers],
        }

    @app.get("/api/qr.svg")
    async def api_qr_svg(request: Request):
        snap = manager.snapshot(request_host=request.headers.get("host", ""))
        qr = qrcode.QRCode(
            version=None,
            error_correction=qrcode.constants.ERROR_CORRECT_M,
            box_size=8,
            border=2,
        )
        qr.add_data(snap["pair_url"])
        qr.make(fit=True)
        img = qr.make_image(image_factory=qrcode.image.svg.SvgPathImage)
        buf = io.BytesIO()
        img.save(buf)
        return Response(content=buf.getvalue(), media_type="image/svg+xml")

    @app.get("/api/qr.png")
    async def api_qr_png(request: Request):
        """QR em PNG (a TV Vega não precisa de lib de QR; só baixa a imagem)."""
        snap = manager.snapshot(request_host=request.headers.get("host", ""))
        qr = qrcode.QRCode(
            version=None,
            error_correction=qrcode.constants.ERROR_CORRECT_M,
            box_size=8,
            border=2,
        )
        qr.add_data(snap["pair_url"])
        qr.make(fit=True)
        img = qr.make_image(image_factory=PilImage, fill_color="black", back_color="white")
        buf = io.BytesIO()
        img.save(buf, format="PNG")
        return Response(
            content=buf.getvalue(),
            media_type="image/png",
            headers={"Cache-Control": "no-cache, no-store, must-revalidate"},
        )

    @app.post("/api/session/start")
    async def api_start(req: StartRequest, request: Request):
        await manager.start_session(region=req.region, max_dph=req.max_dph)
        return manager.snapshot(request_host=request.headers.get("host", ""))

    @app.post("/api/session/pause")
    async def api_pause(request: Request):
        await manager.pause_session()
        return manager.snapshot(request_host=request.headers.get("host", ""))

    @app.post("/api/session/resume")
    async def api_resume(request: Request):
        await manager.resume_session()
        return manager.snapshot(request_host=request.headers.get("host", ""))

    @app.post("/api/session/stop")
    async def api_stop(request: Request):
        await manager.stop_session()
        return manager.snapshot(request_host=request.headers.get("host", ""))

    @app.post("/api/session/panic")
    async def api_panic():
        return await manager.panic_destroy_all()

    @app.post("/api/session/heartbeat")
    async def api_heartbeat():
        manager.touch_activity()
        return {"ok": True, "stage": manager.state.stage}

    @app.websocket("/ws/controller")
    async def ws_controller(ws: WebSocket, token: str = Query(default="")):
        if not manager.validate_token(token):
            await ws.close(code=4401, reason="Invalid session token")
            return

        await ws.accept()
        manager.state.controllers_connected += 1
        manager.touch_activity()
        try:
            await ws.send_json({"type": "hello", "status": manager.snapshot()})
            while True:
                data = await ws.receive_json()
                manager.touch_activity()
                ev_type = data.get("type")
                if ev_type == "ping":
                    snap = manager.snapshot(request_host=ws.headers.get("host", ""))
                    await ws.send_json(
                        {
                            "type": "pong",
                            "ts": data.get("ts"),
                            "stage": snap["stage"],
                            "stream_url": snap["stream_url"],
                            "elapsed_sec": snap["elapsed_sec"],
                            "estimated_cost_usd": snap["estimated_cost_usd"],
                        }
                    )
                elif ev_type == "open_game":
                    manager.state.open_game_requested = True
                    snap = manager.snapshot(request_host=ws.headers.get("host", ""))
                    await ws.send_json({"type": "open_game_ack", "stream_url": snap["stream_url"]})
                elif ev_type == "stop_session":
                    await manager.stop_session(reason="Encerrado pelo controle PWA")
                    await ws.send_json({"type": "status", "status": manager.snapshot()})
                elif ev_type == "hub":
                    sent = await manager.input_bridge.send_event({"type": "hub"})
                    await ws.send_json({"type": "hub_ack", "ok": sent})
                else:
                    await manager.input_bridge.send_event(data)
        except WebSocketDisconnect:
            pass
        finally:
            manager.state.controllers_connected = max(0, manager.state.controllers_connected - 1)

    return app


app = create_app()
