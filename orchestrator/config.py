from __future__ import annotations

import os
from dataclasses import dataclass
from pathlib import Path


@dataclass(frozen=True)
class Settings:
    host: str = os.getenv("GAME_JOTA_HOST", "0.0.0.0")
    port: int = int(os.getenv("GAME_JOTA_PORT", "8787"))
    stream_port: int = int(os.getenv("GAME_JOTA_STREAM_PORT", "8088"))
    tls_enabled: bool = os.getenv("GAME_JOTA_TLS", "false").lower() in ("1", "true", "yes")
    public_host: str = os.getenv("GAME_JOTA_PUBLIC_HOST", "")
    provider: str = os.getenv("GAME_JOTA_PROVIDER", "vastai")
    runtime_mode: str = os.getenv("GAME_JOTA_RUNTIME_MODE", "vm")
    mock_mode: bool = os.getenv("GAME_JOTA_MOCK_MODE", "false").lower() in ("1", "true", "yes")
    max_dph: float = float(os.getenv("GAME_JOTA_MAX_DPH", "0.25"))
    min_reliability: float = float(os.getenv("GAME_JOTA_MIN_RELIABILITY", "0.95"))
    min_inet_up: int = int(os.getenv("GAME_JOTA_MIN_INET_UP", "80"))
    min_inet_down: int = int(os.getenv("GAME_JOTA_MIN_INET_DOWN", "150"))
    preferred_region: str = os.getenv("GAME_JOTA_REGION", "BR")
    auto_launch_app: str = os.getenv("GAME_JOTA_AUTO_LAUNCH", "sober")
    idle_timeout_sec: int = int(os.getenv("GAME_JOTA_IDLE_TIMEOUT_MIN", "10")) * 60
    max_session_sec: int = int(os.getenv("GAME_JOTA_MAX_SESSION_MIN", "150")) * 60
    disk_gb: int = int(os.getenv("GAME_JOTA_DISK_GB", "40"))
    vm_image: str = os.getenv("GAME_JOTA_VM_IMAGE", "docker.io/vastai/kvm:ubuntu_terminal")
    selkies_image: str = os.getenv(
        "GAME_JOTA_SELKIES_IMAGE",
        "ghcr.io/selkies-project/selkies/desktop:2.2.1-ubuntu26.04",
    )
    bootstrap_vm_script: Path = Path(
        os.getenv(
            "GAME_JOTA_BOOTSTRAP_VM_SCRIPT",
            str(Path(__file__).resolve().parent.parent / "scripts" / "bootstrap-vm.sh"),
        )
    )
    vastai_bin: str = os.getenv("GAME_JOTA_VASTAI_BIN", str(Path.home() / ".local/bin/vastai"))
    ssh_key: str = os.getenv("GAME_JOTA_SSH_KEY", str(Path.home() / ".ssh/id_vast_jota"))
    state_dir: Path = Path(os.getenv("GAME_JOTA_STATE_DIR", str(Path.home() / ".cache/game-jota")))
    pwa_dir: Path = Path(
        os.getenv(
            "GAME_JOTA_PWA_DIR",
            str(Path(__file__).resolve().parent.parent / "pwa-controller"),
        )
    )


def load_settings() -> Settings:
    return Settings()
