from __future__ import annotations

import asyncio
import time
from pathlib import Path

from fastapi.testclient import TestClient

from orchestrator.app import create_app
from orchestrator.config import Settings
from orchestrator.providers.base import GpuOffer, compute_offer_score
from orchestrator.providers.mock import MockProvider


def _make_test_app(idle_timeout_sec: int = 600):
    pwa_dir = Path(__file__).resolve().parent.parent.parent / "pwa-controller"
    settings = Settings(
        mock_mode=True,
        provider="mock",
        idle_timeout_sec=idle_timeout_sec,
        pwa_dir=pwa_dir,
    )
    provider = MockProvider()
    return create_app(settings=settings, provider=provider), provider


def test_deterministic_offer_score_prefers_low_ping_brazil():
    br = GpuOffer("1", "vastai", "RTX 5060 Ti", "BR", dph=0.1214, reliability=0.985, inet_up=420, inet_down=880, ping_ms=14.0)
    us = GpuOffer("2", "vastai", "RTX 3060", "US", dph=0.095, reliability=0.99, inet_up=300, inet_down=600, ping_ms=125.0)
    assert compute_offer_score(br, br.ping_ms) < compute_offer_score(us, us.ping_ms)


def test_standby_qr_and_controller_pages():
    app, _ = _make_test_app()
    with TestClient(app) as client:
        assert client.get("/health").status_code == 200
        assert client.get("/").status_code == 200
        assert client.get("/controller").status_code == 200
        assert client.get("/manifest.webmanifest").status_code == 200

        qr = client.get("/api/qr.svg")
        assert qr.status_code == 200
        assert "image/svg+xml" in qr.headers["content-type"]
        assert b"<svg" in qr.content

        qr_png = client.get("/api/qr.png")
        assert qr_png.status_code == 200
        assert qr_png.headers["content-type"] == "image/png"
        assert qr_png.content.startswith(b"\x89PNG")


def test_session_lifecycle_and_websocket_controller():
    app, provider = _make_test_app()
    with TestClient(app) as client:
        start_resp = client.post("/api/session/start", json={"region": "BR"})
        assert start_resp.status_code == 200

        # Wait for mock provision flow to reach READY
        snap = {}
        for _ in range(25):
            snap = client.get("/api/status").json()
            if snap["stage"] == "READY":
                break
            time.sleep(0.1)
        assert snap["stage"] == "READY"
        assert snap["progress"] == 100
        assert snap["instance"] is not None
        token = snap["session_token"]

        # Invalid token must be rejected
        try:
            with client.websocket_connect("/ws/controller?token=wrong-token") as ws:
                ws.receive_json()
            assert False, "Expected WebSocket rejection for invalid token"
        except Exception:
            pass

        # Valid token sends inputs & ping/pong
        with client.websocket_connect(f"/ws/controller?token={token}") as ws:
            hello = ws.receive_json()
            assert hello["type"] == "hello"

            ws.send_json({"type": "ping", "ts": 12345})
            pong = ws.receive_json()
            assert pong["type"] == "pong"
            assert pong["ts"] == 12345

            ws.send_json({"type": "key", "key": "space", "pressed": True})
            ws.send_json({"type": "mouse_move", "dx": 15, "dy": -5})
            ws.send_json({"type": "text", "text": "hello\nrm -rf /"})
            ws.send_json({"type": "key", "key": "Shift_R", "pressed": True})
            ws.send_json({"type": "hub"})
            hub_ack = ws.receive_json()
            assert hub_ack == {"type": "hub_ack", "ok": True}
            # Invalid key should be ignored safely
            ws.send_json({"type": "key", "key": "; id", "pressed": True})
            ws.send_json({"type": "ping", "ts": 99999})
            ws.receive_json()

        after = client.get("/api/status").json()
        assert after["input_events"] == 5
        assert after["last_input"] == "HUB"

        # Stop must destroy active mock instance
        stop_resp = client.post("/api/session/stop").json()
        assert stop_resp["stage"] == "IDLE"
        assert asyncio.run(provider.list_active()) == []


def test_watchdog_destroys_idle_session():
    app, provider = _make_test_app(idle_timeout_sec=1)
    with TestClient(app) as client:
        client.post("/api/session/start", json={"region": "BR"})
        for _ in range(25):
            if client.get("/api/status").json()["stage"] == "READY":
                break
            time.sleep(0.1)
        mgr = app.state.manager
        mgr.state.last_activity_at = time.time() - 10
        triggered = asyncio.run(mgr.check_watchdog_once())
        assert triggered is True
        assert mgr.state.stage == "IDLE"
        assert asyncio.run(provider.list_active()) == []


def test_vastai_docker_usa_imagem_do_console_e_onstart_com_sshd():
    from orchestrator.providers.vastai import VastAIProvider

    settings = Settings(mock_mode=False, provider="vastai", runtime_mode="docker")
    provider = VastAIProvider(settings)
    captured_args: list[list[str]] = []

    async def fake_run(args, stdin_text=None, timeout_s=30):
        captured_args.append(args)
        return '{"new_contract": 99999}'

    provider._run_vastai = fake_run  # type: ignore[method-assign]
    offer = GpuOffer("123", "vastai", "RTX 5060 Ti", "BR", 0.12, 0.99, 400, 800, ping_ms=14.0)
    inst = asyncio.run(provider.create_instance(offer))
    assert inst.instance_id == "99999"
    assert captured_args
    joined = " ".join(captured_args[0])
    assert "ghcr.io/fernandes-yuri/game-jota-console:latest" in joined
    assert "--onstart-cmd" in captured_args[0]
    assert "/opt/game-jota/bin/console-entrypoint.sh" in joined
    assert "unset PUBLIC_KEY" in joined
    assert "SELKIES_ENABLE_BASIC_AUTH=false" in joined
    assert "SELKIES_MODE=websockets" in joined
    assert "--ssh" in captured_args[0] and "--direct" in captured_args[0]
    assert "SELKIES_ENCODER=nvh264enc" not in joined


def test_search_offers_prioriza_br_e_exige_host_verificado():
    from orchestrator.providers.vastai import VastAIProvider

    settings = Settings(mock_mode=False, provider="vastai", runtime_mode="docker", require_verified=True)
    provider = VastAIProvider(settings)
    captured: list[list[str]] = []

    async def fake_run(args, stdin_text=None, timeout_s=30):
        captured.append(args)
        return "[]"

    provider._run_vastai = fake_run  # type: ignore[method-assign]
    asyncio.run(provider.search_offers("BR", 0.25))
    query = captured[0][2]
    assert "geolocation=BR" in query
    assert "verified=true" in query
    assert "dph<=0.25" in query


def test_sober_so_quando_explicitamente_pedido_no_modo_container():
    settings = Settings(mock_mode=True, provider="mock", runtime_mode="docker", auto_launch_app="none")
    manager = create_app(settings=settings, provider=MockProvider()).state.manager
    assert manager._should_launch_sober() is False

    settings = Settings(mock_mode=True, provider="mock", runtime_mode="docker", auto_launch_app="sober")
    manager = create_app(settings=settings, provider=MockProvider()).state.manager
    assert manager._should_launch_sober() is True

    # VM real continua usando o bootstrap-vm.sh (que lê GAME_JOTA_AUTO_LAUNCH)
    settings = Settings(mock_mode=True, provider="mock", runtime_mode="vm", auto_launch_app="sober")
    manager = create_app(settings=settings, provider=MockProvider()).state.manager
    assert manager._should_launch_sober() is False


def test_stream_target_do_proxy_e_stream_url_http_8088(tmp_path):
    settings = Settings(
        mock_mode=True,
        provider="mock",
        stream_target_file=tmp_path / "stream-target.json",
        public_host="192.0.2.10",
    )
    app = create_app(settings=settings, provider=MockProvider())
    manager = app.state.manager

    manager.state.stream_scheme = "https"
    manager._write_stream_target()
    import json

    payload = json.loads(settings.stream_target_file.read_text())
    assert payload == {"scheme": "https", "host": "127.0.0.1", "port": settings.stream_tunnel_port}

    # stream_url exposto para a TV usa SEMPRE o proxy HTTP :8088
    manager.state.stage = "READY"
    snap = manager.snapshot()
    assert snap["stream_url"] == f"http://192.0.2.10:{settings.stream_port}/"
    assert snap["stream_upstream_scheme"] == "https"

    manager._clear_stream_target()
    assert not settings.stream_target_file.exists()


def test_run_vastai_cancelado_mata_subprocesso():
    from orchestrator.providers.vastai import VastAIProvider

    provider = VastAIProvider(Settings(mock_mode=False, provider="vastai"))

    class FakeProc:
        def __init__(self) -> None:
            self.returncode = None
            self.killed = False

        async def communicate(self, input=None):  # noqa: A002 - assinatura do asyncio
            await asyncio.Event().wait()

        def kill(self) -> None:
            self.killed = True

        async def wait(self) -> None:
            self.returncode = -9

    proc = FakeProc()

    async def fake_exec(*_args, **_kwargs):
        return proc

    real_exec = asyncio.create_subprocess_exec
    asyncio.create_subprocess_exec = fake_exec  # type: ignore[assignment]
    try:

        async def run() -> None:
            task = asyncio.create_task(provider._run_vastai(["show", "user", "--raw"]))
            await asyncio.sleep(0.05)
            task.cancel()
            try:
                await task
            except asyncio.CancelledError:
                pass

        asyncio.run(run())
    finally:
        asyncio.create_subprocess_exec = real_exec  # type: ignore[assignment]

    assert proc.killed is True


def test_vastai_parse_instance_inclui_label_para_sweep_de_orfaos():
    from orchestrator.providers.vastai import VastAIProvider

    provider = VastAIProvider(Settings(mock_mode=False, provider="vastai"))
    inst = provider._parse_instance(
        {
            "id": 123,
            "actual_status": "running",
            "gpu_name": "RTX 4000 Ada",
            "geolocation": "BR",
            "dph_total": 0.22,
            "label": "game-jota-console",
            "ports": {},
            "ssh_host": "host",
            "ssh_port": 22,
        }
    )
    assert inst.label == "game-jota-console"
    # labels como lista também é aceito (normalizado para string)
    inst2 = provider._parse_instance({"id": 124, "label": ["game-jota-console"]})
    assert inst2.label == "game-jota-console"


def test_snapshot_expoe_paused_sec_para_pwa_e_tv():
    app, _provider = _make_test_app()
    mgr = app.state.manager
    mgr.state.stage = "PAUSED"
    mgr.state.paused_at = time.time() - 42
    snap = mgr.snapshot()
    assert snap["paused_sec"] >= 42
    mgr.state.paused_at = None
    assert mgr.snapshot()["paused_sec"] == 0


def test_custo_congela_durante_pausa_e_nao_cobra_tempo_pausado():
    app, _provider = _make_test_app()
    mgr = app.state.manager
    now = time.time()
    # começou 100 s atrás; pausou 40 s atrás => 60 s cobráveis, 40 s pausados
    mgr.state.started_at = now - 100
    mgr.state.stage = "PAUSED"
    mgr.state.paused_at = now - 40
    paused = mgr.snapshot()
    assert 58 <= paused["elapsed_sec"] <= 62
    assert paused["paused_sec"] >= 39

    # retoma: o relógio é deslocado e o tempo pausado não entra no custo
    mgr._apply_paused_time_to_clock(now)
    assert mgr.state.paused_at is None
    mgr.state.stage = "READY"
    assert 58 <= mgr._elapsed_seconds(now) <= 62


def test_controller_inlines_apple_touch_icon_base64():
    app, _ = _make_test_app()
    with TestClient(app) as client:
        resp = client.get("/controller")
        assert resp.status_code == 200
        assert "data:image/png;base64," in resp.text
        icon = client.get("/apple-touch-icon.png")
        assert icon.status_code == 200
        assert icon.headers["content-type"] == "image/png"


def test_ws_stop_session_resets_token_and_destroys_instance():
    app, provider = _make_test_app()
    with TestClient(app) as client:
        client.post("/api/session/start", json={"region": "BR"})
        for _ in range(25):
            snap = client.get("/api/status").json()
            if snap["stage"] == "READY":
                break
            time.sleep(0.1)
        old_token = snap["session_token"]
        with client.websocket_connect(f"/ws/controller?token={old_token}") as ws:
            ws.receive_json()
            ws.send_json({"type": "stop_session"})
            msg = ws.receive_json()
            assert msg["type"] == "status"
            assert msg["status"]["stage"] == "IDLE"
        after = client.get("/api/status").json()
        assert after["stage"] == "IDLE"
        assert after["session_token"] != old_token
        assert asyncio.run(provider.list_active()) == []


def test_watchdog_destroi_gpu_pausada_apos_timeout():
    pwa_dir = Path(__file__).resolve().parent.parent.parent / "pwa-controller"
    settings = Settings(
        mock_mode=True, provider="mock", paused_timeout_sec=60, pwa_dir=pwa_dir
    )
    provider = MockProvider()
    app = create_app(settings=settings, provider=provider)
    with TestClient(app) as client:
        client.post("/api/session/start", json={"region": "BR"})
        for _ in range(25):
            if client.get("/api/status").json()["stage"] == "READY":
                break
            time.sleep(0.1)
        paused = client.post("/api/session/pause").json()
        assert paused["stage"] == "PAUSED"
        assert "paused_sec" in paused
        mgr = app.state.manager
        # 2 min pausada com limite de 1 min → watchdog destrói (disco cobrando)
        mgr.state.paused_at = time.time() - 120
        assert asyncio.run(mgr.check_watchdog_once()) is True
        assert mgr.state.stage == "IDLE"
        assert mgr.state.paused_at is None
        assert asyncio.run(provider.list_active()) == []


def test_watchdog_preserva_gpu_pausada_recente():
    pwa_dir = Path(__file__).resolve().parent.parent.parent / "pwa-controller"
    settings = Settings(
        mock_mode=True, provider="mock", paused_timeout_sec=600, pwa_dir=pwa_dir
    )
    provider = MockProvider()
    app = create_app(settings=settings, provider=provider)
    with TestClient(app) as client:
        client.post("/api/session/start", json={"region": "BR"})
        for _ in range(25):
            if client.get("/api/status").json()["stage"] == "READY":
                break
            time.sleep(0.1)
        client.post("/api/session/pause")
        mgr = app.state.manager
        mgr.state.paused_at = time.time() - 10
        assert asyncio.run(mgr.check_watchdog_once()) is False
        assert mgr.state.stage == "PAUSED"
        client.post("/api/session/stop")


def test_pause_and_resume_session():
    app, provider = _make_test_app()
    with TestClient(app) as client:
        client.post("/api/session/start", json={"region": "BR"})
        for _ in range(25):
            if client.get("/api/status").json()["stage"] == "READY":
                break
            time.sleep(0.1)

        paused = client.post("/api/session/pause").json()
        assert paused["stage"] == "PAUSED"
        assert len(asyncio.run(provider.list_active())) == 1

        client.post("/api/session/resume")
        for _ in range(25):
            if client.get("/api/status").json()["stage"] == "READY":
                break
            time.sleep(0.1)
        assert client.get("/api/status").json()["stage"] == "READY"

        client.post("/api/session/stop")
        assert asyncio.run(provider.list_active()) == []


def test_vastai_vm_mode_uses_kvm_image_and_vms_enabled():
    from orchestrator.providers.vastai import VastAIProvider

    settings = Settings(mock_mode=False, provider="vastai", runtime_mode="vm")
    provider = VastAIProvider(settings)
    captured: list[list[str]] = []

    async def fake_run(args, stdin_text=None, timeout_s=30):
        captured.append(args)
        if args[0] == "search":
            return "[]"
        return '{"new_contract": 77777}'

    provider._run_vastai = fake_run  # type: ignore[method-assign]
    asyncio.run(provider.search_offers("US", 0.25))
    assert "vms_enabled=true" in " ".join(captured[0])

    offer = GpuOffer("555", "vastai", "RTX 3060", "Quebec, CA", 0.127, 0.99, 1000, 1000, ping_ms=110.0)
    inst = asyncio.run(provider.create_instance(offer))
    assert inst.instance_id == "77777"
    create_cmd = " ".join(captured[1])
    assert "docker.io/vastai/kvm:ubuntu_terminal" in create_cmd
    assert "--disk 40" in create_cmd



