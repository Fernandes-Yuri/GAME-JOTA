from __future__ import annotations

import asyncio

from orchestrator.config import Settings
from orchestrator.r2_sync import (
    LIBRARY_PATHS,
    RCLONE_CONFIG_PATH,
    SAVES_PATHS,
    R2Sync,
    SyncResult,
)

CREDENTIALS = {
    "r2_endpoint": "https://abc123def456.r2.cloudflarestorage.com",
    "r2_access_key_id": "A" * 32,
    "r2_secret_access_key": "S" * 64,
    "r2_bucket": "game-jota",
}


def make_settings(**overrides) -> Settings:
    base = {"runtime_mode": "docker", "ssh_key": "/tmp/fake-ssh-key"}
    base.update(CREDENTIALS)
    base.update(overrides)
    return Settings(**base)


class FakeRunner:
    def __init__(self, responses=None) -> None:
        self.calls: list[dict] = []
        self.responses = list(responses or [])

    async def __call__(self, host, port, command, *, stdin=None, timeout=60):
        self.calls.append(
            {
                "host": host,
                "port": port,
                "command": command,
                "stdin": stdin,
                "timeout": timeout,
            }
        )
        if self.responses:
            return self.responses.pop(0)
        return 0, ""


def output_for(paths) -> str:
    return "\n".join(f"{path} rc=0" for path in paths) + "\n"


def test_sem_configuracao_degrada_sem_chamar_ssh():
    sync = R2Sync(Settings(runtime_mode="docker"), runner=FakeRunner())
    assert sync.configured is False
    result = asyncio.run(sync.download_library("1.2.3.4", 2222))
    assert result == SyncResult(attempted=False, ok=False, detail="R2 não configurado")
    assert sync._runner.calls == []  # type: ignore[attr-defined]


def test_config_rejeita_injecao_em_bucket_endpoint_e_chaves():
    assert R2Sync(make_settings(r2_bucket="game-jota; rm -rf /"), runner=FakeRunner()).configured is False
    assert R2Sync(make_settings(r2_bucket="Game_Jota"), runner=FakeRunner()).configured is False
    assert R2Sync(make_settings(r2_endpoint="http://abc.r2.cloudflarestorage.com"), runner=FakeRunner()).configured is False
    assert R2Sync(make_settings(r2_endpoint="https://abc.r2.cloudflarestorage.com\nx=y"), runner=FakeRunner()).configured is False
    assert R2Sync(make_settings(r2_access_key_id="curto"), runner=FakeRunner()).configured is False
    assert R2Sync(make_settings(r2_secret_access_key="chave\ncom quebra"), runner=FakeRunner()).configured is False


def test_credenciais_via_stdin_nunca_em_argv():
    runner = FakeRunner()
    sync = R2Sync(make_settings(), runner=runner)
    assert asyncio.run(sync.install_credentials("10.0.0.1", 2222)) is True

    assert len(runner.calls) == 1
    call = runner.calls[0]
    assert call["stdin"] is not None
    config = call["stdin"].decode("utf-8")
    assert CREDENTIALS["r2_access_key_id"] in config
    assert CREDENTIALS["r2_secret_access_key"] in config
    assert CREDENTIALS["r2_endpoint"] in config
    # argv remoto só tem o caminho do arquivo; nenhum segredo.
    assert CREDENTIALS["r2_access_key_id"] not in call["command"]
    assert CREDENTIALS["r2_secret_access_key"] not in call["command"]
    assert RCLONE_CONFIG_PATH in call["command"]
    assert "chmod 600" in call["command"]
    assert "/dev/shm" in call["command"]
    assert sync._installed_for == ("10.0.0.1", 2222)  # type: ignore[attr-defined]


def test_download_paralelo_baixa_roms_firmware_e_saves():
    runner = FakeRunner(responses=[(0, ""), (0, output_for(LIBRARY_PATHS))])
    sync = R2Sync(make_settings(r2_max_parallel=4), runner=runner)
    result = asyncio.run(sync.download_library("10.0.0.1", 2222))

    assert result.ok is True
    assert result.attempted is True
    assert len(runner.calls) == 2  # credenciais + download
    command = runner.calls[1]["command"]
    for path in LIBRARY_PATHS:
        assert path in command
    # destino padronizado no bucket e origem na biblioteca local
    assert f'r2:$BUCKET/$rel' in command
    assert "--transfers 4" in command
    assert "MAX=4" in command
    assert "rc=$?" in command
    # bucket injetado como variável de shell validada, não interpolação livre
    assert "BUCKET=game-jota" in command


def test_download_bucket_vazio_e_timeout_nao_derrubam_sessao():
    empty = FakeRunner(
        responses=[(0, ""), (0, "".join(f"{p} rc=0 empty\n" for p in LIBRARY_PATHS))]
    )
    sync = R2Sync(make_settings(), runner=empty)
    assert asyncio.run(sync.download_library("10.0.0.1", 2222)).ok is True

    timeout = FakeRunner(responses=[(0, ""), (124, "timeout")])
    sync2 = R2Sync(make_settings(), runner=timeout)
    result = asyncio.run(sync2.download_library("10.0.0.1", 2222))
    assert result.attempted is True
    assert result.ok is False
    assert result.detail == "timeout"


def test_download_incompleto_reporta_falha_sem_plantar():
    runner = FakeRunner(
        responses=[
            (0, ""),
            (0, "roms/psp rc=0\nroms/ps2 rc=5\n"),
        ]
    )
    sync = R2Sync(make_settings(), runner=runner)
    result = asyncio.run(sync.download_library("10.0.0.1", 2222))
    assert result.ok is False
    assert "roms/ps2" in result.detail
    assert "roms/ps3" in result.detail  # ausente no output


def test_upload_envia_somente_saves():
    runner = FakeRunner(responses=[(0, ""), (0, output_for(SAVES_PATHS))])
    sync = R2Sync(make_settings(), runner=runner)
    result = asyncio.run(sync.upload_saves("10.0.0.1", 2222))

    assert result.ok is True
    command = runner.calls[1]["command"]
    for path in SAVES_PATHS:
        assert path in command
    assert "roms/" not in command
    assert 'copy "$ROOT/$rel" "r2:$BUCKET/$rel"' in command
    assert "--transfers 2" in command


def test_ssh_falhou_no_upload_nao_propaga_excecao():
    class ExplodingRunner:
        def __init__(self):
            self.calls = 0

        async def __call__(self, host, port, command, *, stdin=None, timeout=60):
            self.calls += 1
            if stdin is not None:  # instalação das credenciais OK
                return 0, ""
            raise ConnectionError("rede caiu")

    sync = R2Sync(make_settings(), runner=ExplodingRunner())
    result = asyncio.run(sync.upload_saves("10.0.0.1", 2222))
    assert result.attempted is True
    assert result.ok is False
    assert "ConnectionError" in result.detail


def test_cleanup_remove_config_tmpfs():
    runner = FakeRunner()
    sync = R2Sync(make_settings(), runner=runner)
    asyncio.run(sync.install_credentials("10.0.0.1", 2222))
    asyncio.run(sync.cleanup("10.0.0.1", 2222))
    cleanup_cmd = runner.calls[-1]["command"]
    assert "rm -f" in cleanup_cmd and RCLONE_CONFIG_PATH in cleanup_cmd
    assert sync._installed_for is None  # type: ignore[attr-defined]


def test_settings_repr_nao_vaza_credenciais():
    text = repr(make_settings())
    assert CREDENTIALS["r2_access_key_id"] not in text
    assert CREDENTIALS["r2_secret_access_key"] not in text
    assert CREDENTIALS["r2_endpoint"] in text  # endpoint/ID são metadados aceitáveis


def test_reinstala_credenciais_ao_trocar_de_instancia():
    runner = FakeRunner()
    sync = R2Sync(make_settings(), runner=runner)
    asyncio.run(sync.install_credentials("10.0.0.1", 2222))
    asyncio.run(sync.install_credentials("10.0.0.2", 2223))
    assert len([c for c in runner.calls if c["stdin"] is not None]) == 2
