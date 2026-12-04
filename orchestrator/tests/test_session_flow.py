from __future__ import annotations

import asyncio
import json

from orchestrator.config import Settings
from orchestrator.providers.base import (
    AccountBalance,
    ActiveInstance,
    CloudProvider,
    GpuOffer,
)
from orchestrator.r2_sync import SyncResult
from orchestrator.session_manager import SessionManager

SSH_KEY = "/tmp/fake-ssh-key"
R2 = {
    "r2_endpoint": "https://abc123def456.r2.cloudflarestorage.com",
    "r2_access_key_id": "A" * 32,
    "r2_secret_access_key": "S" * 64,
    "r2_bucket": "game-jota",
}


class FakeProvider(CloudProvider):
    name = "vastai"

    def __init__(self) -> None:
        self.created = 0
        self.destroyed: list[str] = []
        self.paused: list[str] = []
        self.orphans: list[ActiveInstance] = []

    async def search_offers(self, region: str, max_dph: float) -> list[GpuOffer]:
        return [
            GpuOffer(
                "1",
                "vastai",
                "Tesla P40",
                "Brazil, BR",
                0.12,
                0.99,
                400,
                800,
                ping_ms=20.0,
            )
        ]

    async def create_instance(self, offer: GpuOffer) -> ActiveInstance:
        self.created += 1
        return ActiveInstance(
            "42", "vastai", "created", gpu_name=offer.gpu_name, region=offer.region, dph=offer.dph
        )

    async def get_instance(self, instance_id: str) -> ActiveInstance:
        return ActiveInstance(
            instance_id,
            "vastai",
            "running",
            gpu_name="Tesla P40",
            region="Brazil, BR",
            dph=0.12,
            ssh_host="10.0.0.2",
            ssh_port=2222,
        )

    async def destroy_instance(self, instance_id: str) -> bool:
        self.destroyed.append(instance_id)
        return True

    async def pause_instance(self, instance_id: str) -> bool:
        self.paused.append(instance_id)
        return True

    async def resume_instance(self, instance_id: str) -> bool:
        return True

    async def list_active(self) -> list[ActiveInstance]:
        return list(self.orphans)

    async def get_balance(self) -> AccountBalance:
        return AccountBalance(self.name, 5.5, 0)


def make_manager(tmp_path, **settings_overrides) -> tuple[SessionManager, FakeProvider, list[str]]:
    base = dict(
        provider="vastai",
        runtime_mode="docker",
        mock_mode=False,
        auto_launch_app="none",
        ssh_key=SSH_KEY,
        stream_target_file=tmp_path / "stream-target.json",
        r2_download_timeout_sec=5,
        r2_upload_timeout_sec=5,
        **R2,
    )
    base.update(settings_overrides)
    settings = Settings(**base)
    provider = FakeProvider()
    manager = SessionManager(settings, provider)
    calls: list[str] = []

    async def fake_probe_ssh(_host, _port):
        calls.append("ssh")
        return True

    async def fake_r2_download(_host, _port):
        calls.append("r2")
        return SyncResult(attempted=True, ok=True)

    async def fake_probe_selkies(_host, _port):
        calls.append("selkies")
        return True

    async def fake_open_tunnel(_host, _port):
        calls.append("tunnel")
        manager.state.stream_scheme = "https"
        manager._write_stream_target()

    async def fake_input_connect(_host, _port):
        calls.append("input")

    async def fake_saves(_reason):
        if manager.state.instance is not None:
            calls.append("saves")

    async def fake_destroy(instance_id):
        calls.append("destroy")
        return await FakeProvider.destroy_instance(provider, instance_id)

    manager._probe_ssh_ready = fake_probe_ssh  # type: ignore[method-assign]
    manager._r2_download_best_effort = fake_r2_download  # type: ignore[method-assign]
    manager._probe_remote_selkies = fake_probe_selkies  # type: ignore[method-assign]
    manager._open_stream_tunnel = fake_open_tunnel  # type: ignore[method-assign]
    manager.input_bridge.connect = fake_input_connect  # type: ignore[method-assign]
    manager._r2_upload_best_effort_for_instance = fake_saves  # type: ignore[method-assign]
    provider.destroy_instance = fake_destroy  # type: ignore[method-assign]
    return manager, provider, calls


def test_fluxo_docker_ordem_ssh_r2_selkies_tunel_input_e_ready(tmp_path):
    manager, provider, calls = make_manager(tmp_path)

    async def run() -> None:
        await manager.start_session()
        assert manager._start_task is not None
        await manager._start_task

    asyncio.run(run())

    assert manager.state.stage == "READY"
    assert provider.created == 1
    assert calls[:5] == ["ssh", "r2", "selkies", "tunnel", "input"]
    # Alvo do proxy publicado com o esquema descoberto do Selkies
    payload = json.loads(manager.settings.stream_target_file.read_text())
    assert payload["scheme"] == "https"
    assert payload["port"] == manager.settings.stream_tunnel_port
    # snapshot expõe stream_url HTTP :8088 e dph da oferta
    snap = manager.snapshot()
    assert snap["stream_url"] is not None and snap["stream_url"].endswith(":8088/")
    assert snap["instance"]["id"] == "42"

    # STOP: saves ANTES do destroy
    asyncio.run(manager.stop_session())
    assert calls[-2:] == ["saves", "destroy"]
    assert provider.destroyed == ["42"]
    assert manager.state.stage == "IDLE"
    assert not manager.settings.stream_target_file.exists()


def test_falha_no_selkies_ainda_salva_saves_e_destroi(tmp_path, monkeypatch):
    manager, provider, calls = make_manager(tmp_path)

    async def probe_selkies_fail(_host, _port):
        calls.append("selkies")
        return False

    manager._probe_remote_selkies = probe_selkies_fail  # type: ignore[method-assign]

    async def fast_sleep(_seconds):
        return None

    monkeypatch.setattr("orchestrator.session_manager.asyncio.sleep", fast_sleep)

    async def run() -> None:
        await manager.start_session()
        assert manager._start_task is not None
        await manager._start_task

    asyncio.run(run())

    assert manager.state.stage == "ERROR"
    # tentou Selkies até o timeout e, antes de destruir, salvou os saves
    assert calls.count("selkies") >= 2
    assert calls[-2:] == ["saves", "destroy"]
    assert provider.destroyed == ["42"]
    assert manager.state.instance is None


def test_startup_sweep_destroi_orfas_do_projeto_e_preserva_outras_cargas(tmp_path):
    manager, provider, _calls = make_manager(tmp_path)
    provider.orphans = [
        ActiveInstance("99", "vastai", "running", label="game-jota-console"),
        ActiveInstance("100", "vastai", "running", label="outra-carga"),
    ]

    survivors = asyncio.run(manager.startup_sweep())

    assert provider.destroyed == ["99"]
    assert [inst.instance_id for inst in survivors] == ["100"]


def test_startup_sweep_repete_listagem_quando_cli_falha(tmp_path):
    manager, provider, _calls = make_manager(tmp_path)
    provider.orphans = [
        ActiveInstance("99", "vastai", "running", label="game-jota-console"),
    ]
    real_list_active = provider.list_active
    attempts = {"n": 0}

    async def flaky_list_active():
        attempts["n"] += 1
        if attempts["n"] == 1:
            raise RuntimeError("CLI falhou (transitório)")
        return await real_list_active()

    provider.list_active = flaky_list_active  # type: ignore[method-assign]
    asyncio.run(manager.startup_sweep())

    assert attempts["n"] >= 2
    assert provider.destroyed == ["99"]


def test_startup_sweep_respeita_opt_out(tmp_path):
    manager, provider, _calls = make_manager(tmp_path, destroy_orphans_on_start=False)
    provider.orphans = [
        ActiveInstance("99", "vastai", "running", label="game-jota-console"),
    ]

    survivors = asyncio.run(manager.startup_sweep())

    assert provider.destroyed == []
    assert [inst.instance_id for inst in survivors] == ["99"]


def test_stop_destroi_orfaos_do_projeto_mas_nao_outras_cargas(tmp_path):
    manager, provider, calls = make_manager(tmp_path)
    provider.orphans = [
        ActiveInstance("99", "vastai", "running", label="game-jota-console"),
        ActiveInstance("100", "vastai", "running", label="outra-carga-do-usuario"),
    ]

    asyncio.run(manager.stop_session())

    # só a instância do GAME-JOTA é destruída; a carga alheia permanece
    assert provider.destroyed == ["99"]
    assert manager.state.stage == "IDLE"


def test_cancelar_durante_create_ainda_destroi_instancia_criada(tmp_path):
    manager, provider, calls = make_manager(tmp_path)
    entered = asyncio.Event()

    async def hang_create(_offer):
        provider.orphans.append(
            ActiveInstance("77", "vastai", "running", label="game-jota-console")
        )
        entered.set()
        await asyncio.Event().wait()

    provider.create_instance = hang_create  # type: ignore[method-assign]

    async def run() -> None:
        await manager.start_session()
        await asyncio.wait_for(entered.wait(), timeout=2)
        await manager.stop_session()

    asyncio.run(run())

    # a instância criada durante o cancelamento não fica órfã cobrando
    assert provider.destroyed == ["77"]
    assert manager.state.stage == "IDLE"


def test_stop_encerra_tunel_e_nao_chama_destroy_sem_instancia(tmp_path):
    manager, provider, calls = make_manager(tmp_path)

    async def run() -> None:
        await manager.stop_session()

    asyncio.run(run())
    assert manager.state.stage == "IDLE"
    assert provider.destroyed == []
    assert calls == []
