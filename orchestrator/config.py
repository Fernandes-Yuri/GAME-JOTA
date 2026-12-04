from __future__ import annotations

import os
from dataclasses import dataclass, field
from pathlib import Path


@dataclass(frozen=True)
class Settings:
    host: str = os.getenv("GAME_JOTA_HOST", "0.0.0.0")
    port: int = int(os.getenv("GAME_JOTA_PORT", "8787"))
    stream_port: int = int(os.getenv("GAME_JOTA_STREAM_PORT", "8088"))
    tls_enabled: bool = os.getenv("GAME_JOTA_TLS", "false").lower() in ("1", "true", "yes")
    public_host: str = os.getenv("GAME_JOTA_PUBLIC_HOST", "")
    provider: str = os.getenv("GAME_JOTA_PROVIDER", "vastai")
    runtime_mode: str = os.getenv("GAME_JOTA_RUNTIME_MODE", "docker")
    mock_mode: bool = os.getenv("GAME_JOTA_MOCK_MODE", "false").lower() in ("1", "true", "yes")
    max_dph: float = float(os.getenv("GAME_JOTA_MAX_DPH", "0.25"))
    min_reliability: float = float(os.getenv("GAME_JOTA_MIN_RELIABILITY", "0.95"))
    min_inet_up: int = int(os.getenv("GAME_JOTA_MIN_INET_UP", "80"))
    min_inet_down: int = int(os.getenv("GAME_JOTA_MIN_INET_DOWN", "150"))
    preferred_region: str = os.getenv("GAME_JOTA_REGION", "BR")
    # A imagem do console já sobe o Hub pelo autostart; Sober só quando
    # pedido explicitamente (VM/fallback Roblox).
    auto_launch_app: str = os.getenv("GAME_JOTA_AUTO_LAUNCH", "none")
    idle_timeout_sec: int = int(os.getenv("GAME_JOTA_IDLE_TIMEOUT_MIN", "10")) * 60
    # Instância apenas "pausada" (stop) continua cobrando disco no Vast.ai.
    # Depois deste tempo o watchdog destrói a instância automaticamente.
    paused_timeout_sec: int = int(os.getenv("GAME_JOTA_PAUSED_TIMEOUT_MIN", "30")) * 60
    # Ao subir o serviço, destrói instâncias órfãs do próprio projeto (uma
    # sessão não é recuperável após restart: túnel/estado foram perdidos e a
    # GPU continuaria cobrando). Cargas de outros labels nunca são tocadas.
    destroy_orphans_on_start: bool = os.getenv(
        "GAME_JOTA_DESTROY_ORPHANS_ON_START", "true"
    ).lower() in ("1", "true", "yes")
    max_session_sec: int = int(os.getenv("GAME_JOTA_MAX_SESSION_MIN", "150")) * 60
    disk_gb: int = int(os.getenv("GAME_JOTA_DISK_GB", "40"))
    vm_image: str = os.getenv("GAME_JOTA_VM_IMAGE", "docker.io/vastai/kvm:ubuntu_terminal")
    selkies_image: str = os.getenv(
        "GAME_JOTA_SELKIES_IMAGE",
        "ghcr.io/selkies-project/selkies/desktop:2.2.1-ubuntu26.04",
    )
    # Imagem do mini console (PPSSPP/PCSX2/RPCS3 + Hub + Selkies) publicada
    # pelo workflow "Build console image" no GHCR.
    console_image: str = os.getenv(
        "GAME_JOTA_CONSOLE_IMAGE",
        "ghcr.io/fernandes-yuri/game-jota-console:latest",
    )
    # Túnel SSH sempre escuta em localhost; o proxy HTTP :8088 é o único
    # ponto que fala com a TV/celular (e encaminha as APIs do orquestrador).
    stream_tunnel_port: int = int(os.getenv("GAME_JOTA_STREAM_TUNNEL_PORT", "18080"))
    # O Selkies/WebCodecs EXIGE Secure Context: além do proxy HTTP :8088
    # (APIs + QR para a TV), o player é servido em HTTPS self-signed :8443.
    stream_tls_port: int = int(os.getenv("GAME_JOTA_STREAM_TLS_PORT", "8443"))
    tls_cert_file: str = os.getenv(
        "GAME_JOTA_TLS_CERT", str(Path.home() / ".config/game-jota/cert.pem")
    )
    tls_key_file: str = os.getenv(
        "GAME_JOTA_TLS_KEY", str(Path.home() / ".config/game-jota/key.pem")
    )
    stream_target_file: Path = Path(
        os.getenv(
            "GAME_JOTA_STREAM_TARGET_FILE",
            str(Path.home() / ".cache" / "game-jota" / "stream-target.json"),
        )
    )
    # Critérios "seguros" de oferta: hosts verificados pelo Vast.ai.
    require_verified: bool = os.getenv(
        "GAME_JOTA_REQUIRE_VERIFIED", "true"
    ).lower() in ("1", "true", "yes")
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

    # --- Cloudflare R2 (biblioteca + saves) ---------------------------------
    # As chaves são carregadas de ~/.config/game-jota/env (chmod 600) e nunca
    # aparecem no repr/logs (repr=False funciona como cinto de segurança).
    r2_endpoint: str = field(
        default_factory=lambda: os.getenv("R2_ENDPOINT", "").strip()
    )
    r2_access_key_id: str = field(
        default_factory=lambda: os.getenv("R2_ACCESS_KEY_ID", "").strip(),
        repr=False,
    )
    r2_secret_access_key: str = field(
        default_factory=lambda: os.getenv("R2_SECRET_ACCESS_KEY", "").strip(),
        repr=False,
    )
    r2_bucket: str = field(
        default_factory=lambda: os.getenv("R2_BUCKET", "").strip()
    )
    r2_download_timeout_sec: int = field(
        default_factory=lambda: int(
            os.getenv("GAME_JOTA_R2_DOWNLOAD_TIMEOUT_SEC", "300")
        )
    )
    r2_upload_timeout_sec: int = field(
        default_factory=lambda: int(
            os.getenv("GAME_JOTA_R2_UPLOAD_TIMEOUT_SEC", "180")
        )
    )
    r2_max_parallel: int = field(
        default_factory=lambda: int(os.getenv("GAME_JOTA_R2_MAX_PARALLEL", "4"))
    )

    @property
    def r2_enabled(self) -> bool:
        """True apenas quando todas as quatro variáveis R2 estão presentes."""
        return bool(
            self.r2_endpoint
            and self.r2_access_key_id
            and self.r2_secret_access_key
            and self.r2_bucket
        )


def load_settings() -> Settings:
    return Settings()
