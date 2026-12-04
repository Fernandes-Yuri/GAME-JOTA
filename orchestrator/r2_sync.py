"""Sincronização de biblioteca (ROMs/firmware) e saves com o Cloudflare R2.

Regras de segurança (repo público + GPU efêmera):

* As credenciais chegam por variável de ambiente (``R2_*`` em
  ``~/.config/game-jota/env``) e NUNCA aparecem em ``argv``, logs ou snapshots.
* O arquivo ``rclone.conf`` é enviado pela entrada padrão (stdin) do SSH e
  gravado em ``tmpfs`` (``/dev/shm``, RAM) dentro da GPU — nunca no disco da
  instância nem no disco do homelab.
* O modo de falha é "degradação graciosa": sem R2 configurado, com bucket vazio
  ou com bucket somente leitura, a sessão continua funcionando (apenas sem
  persistência). A biblioteca/saves locais continuam utilizáveis.
* Nenhum comando remoto contém credenciais: só o caminho do ``rclone.conf``.
"""

from __future__ import annotations

import asyncio
import logging
import re
from dataclasses import dataclass
from typing import Optional, Protocol

from orchestrator.config import Settings

logger = logging.getLogger("game-jota.r2")

# Padronização acordada da Fase 2 (chaves dentro do bucket).
LIBRARY_PATHS: tuple[str, ...] = (
    "roms/psp",
    "roms/ps2",
    "roms/ps3",
    "firmware",
    "saves/psp",
    "saves/ps2",
    "saves/ps3",
)
SAVES_PATHS: tuple[str, ...] = ("saves/psp", "saves/ps2", "saves/ps3")

# tmpfs (RAM) dentro da GPU; some junto com a instância destruída.
RCLONE_CONFIG_PATH = "/dev/shm/game-jota/rclone.conf"
REMOTE_LIBRARY_ROOT = "/mnt/game-jota"

_BUCKET_RE = re.compile(r"^[a-z0-9](?:[a-z0-9-]{1,61}[a-z0-9])?$")
_ENDPOINT_RE = re.compile(r"^https://[A-Za-z0-9.-]+$")
_KEY_RE = re.compile(r"^[A-Za-z0-9+/=_-]{16,256}$")
_RC_LINE_RE = re.compile(r"^(?P<path>\S+) rc=(?P<rc>\d+)")


class SshRunner(Protocol):
    """Executa um comando remoto e devolve (returncode, saída combinada)."""

    async def __call__(
        self,
        host: str,
        port: int,
        command: str,
        *,
        stdin: Optional[bytes] = None,
        timeout: float = 60,
    ) -> tuple[int, str]: ...


class SubprocessSshRunner:
    """Runner SSH padrão (mesmas opções usadas no restante do orquestrador)."""

    def __init__(self, ssh_key: str) -> None:
        self.ssh_key = ssh_key

    async def __call__(
        self,
        host: str,
        port: int,
        command: str,
        *,
        stdin: Optional[bytes] = None,
        timeout: float = 60,
    ) -> tuple[int, str]:
        proc = await asyncio.create_subprocess_exec(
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
            str(port),
            f"root@{host}",
            command,
            stdin=asyncio.subprocess.PIPE if stdin is not None else asyncio.subprocess.DEVNULL,
            stdout=asyncio.subprocess.PIPE,
            stderr=asyncio.subprocess.STDOUT,
        )
        try:
            stdout, _ = await asyncio.wait_for(
                proc.communicate(input=stdin),
                timeout=timeout,
            )
        except asyncio.TimeoutError:
            try:
                proc.kill()
                await proc.wait()
            except ProcessLookupError:
                pass
            return 124, "timeout"
        return proc.returncode if proc.returncode is not None else 1, stdout.decode(
            "utf-8", errors="ignore"
        )


@dataclass
class SyncResult:
    """Resultado de uma sincronização R2 (nunca contém credenciais)."""

    attempted: bool
    ok: bool
    detail: str = ""

    @property
    def skipped(self) -> bool:
        return not self.attempted


class R2Sync:
    """Orquestra download biblioteca/saves e upload de saves via rclone remoto."""

    def __init__(self, settings: Settings, runner: Optional[SshRunner] = None) -> None:
        self.settings = settings
        self._runner: SshRunner = runner or SubprocessSshRunner(settings.ssh_key)
        self._installed_for: Optional[tuple[str, int]] = None

    # ------------------------------------------------------------------ config
    @property
    def configured(self) -> bool:
        s = self.settings
        return bool(
            s.r2_endpoint
            and s.r2_access_key_id
            and s.r2_secret_access_key
            and s.r2_bucket
        ) and bool(
            _ENDPOINT_RE.match(s.r2_endpoint)
            and _KEY_RE.match(s.r2_access_key_id)
            and _KEY_RE.match(s.r2_secret_access_key)
            and _BUCKET_RE.match(s.r2_bucket)
        )

    def rclone_config(self) -> str:
        """Conteúdo INI do rclone (dado sensível — nunca logar)."""
        if not self.configured:
            raise RuntimeError("R2 não configurado")
        return (
            "[r2]\n"
            "type = s3\n"
            "provider = Cloudflare\n"
            f"access_key_id = {self.settings.r2_access_key_id}\n"
            f"secret_access_key = {self.settings.r2_secret_access_key}\n"
            f"endpoint = {self.settings.r2_endpoint}\n"
            "acl = private\n"
            "no_check_bucket = true\n"
        )

    # --------------------------------------------------------------- credenciais
    async def install_credentials(self, host: str, port: int) -> bool:
        """Envia o rclone.conf por stdin do SSH e grava em tmpfs (RAM)."""
        if not self.configured:
            logger.info("R2 não configurado — sessão seguirá sem biblioteca/saves remotos")
            return False
        command = (
            "umask 077; "
            "mkdir -p /dev/shm/game-jota && "
            f"cat > {RCLONE_CONFIG_PATH} && "
            f"chmod 600 {RCLONE_CONFIG_PATH} && "
            f"test -s {RCLONE_CONFIG_PATH}"
        )
        try:
            rc, _out = await self._runner(
                host,
                port,
                command,
                stdin=self.rclone_config().encode("utf-8"),
                timeout=30,
            )
        except Exception as exc:  # pragma: no cover - rede/SSH
            logger.warning("R2: falha ao instalar credenciais de runtime (%s)", type(exc).__name__)
            return False
        if rc != 0:
            logger.warning("R2: instalação das credenciais falhou (rc=%s)", rc)
            return False
        self._installed_for = (host, port)
        logger.info("R2: credenciais de runtime instaladas em tmpfs na GPU")
        return True

    async def _ensure_credentials(self, host: str, port: int) -> bool:
        if self._installed_for == (host, port):
            return True
        return await self.install_credentials(host, port)

    # ------------------------------------------------------------------ download
    def _download_script(self) -> str:
        bucket = self.settings.r2_bucket
        max_parallel = max(1, min(int(self.settings.r2_max_parallel), len(LIBRARY_PATHS)))
        paths = " ".join(LIBRARY_PATHS)
        return (
            "set -u\n"
            f"CFG={RCLONE_CONFIG_PATH}\n"
            f"BUCKET={bucket}\n"
            f"ROOT={REMOTE_LIBRARY_ROOT}\n"
            f"MAX={max_parallel}\n"
            'RL="$(command -v rclone 2>/dev/null || true)"\n'
            'if [ -z "$RL" ]; then echo "R2_SYNC_SKIPPED rclone_ausente"; exit 0; fi\n'
            'mkdir -p "$ROOT"/roms/psp "$ROOT"/roms/ps2 "$ROOT"/roms/ps3 '
            '"$ROOT"/firmware "$ROOT"/saves/psp "$ROOT"/saves/ps2 "$ROOT"/saves/ps3\n'
            "run_one() {\n"
            '  rel="$1"\n'
            '  out=$("$RL" copy "r2:$BUCKET/$rel" "$ROOT/$rel" --config "$CFG" '
            "--transfers 4 --checkers 8 --contimeout 15s --timeout 120s "
            "--retries 2 --low-level-retries 3 --stats 0 --log-level ERROR 2>&1)\n"
            "  rc=$?\n"
            '  if [ "$rc" -eq 0 ]; then echo "$rel rc=0"\n'
            '  elif printf "%s" "$out" | grep -qi "directory not found"; then '
            'echo "$rel rc=0 empty"\n'
            '  else echo "$rel rc=$rc"; fi\n'
            "}\n"
            "running=0\n"
            f'for rel in {paths}; do\n'
            '  if [ "$running" -ge "$MAX" ]; then wait -n 2>/dev/null || true; '
            'running=$((running-1)); fi\n'
            '  run_one "$rel" &\n'
            "  running=$((running+1))\n"
            "done\n"
            "wait\n"
        )

    async def download_library(self, host: str, port: int) -> SyncResult:
        """Baixa roms (psp/ps2/ps3), firmware e saves em paralelo."""
        if not self.configured:
            return SyncResult(attempted=False, ok=False, detail="R2 não configurado")
        if not await self._ensure_credentials(host, port):
            return SyncResult(attempted=True, ok=False, detail="credenciais não instaladas")
        try:
            rc, output = await self._runner(
                host,
                port,
                self._download_script(),
                timeout=float(self.settings.r2_download_timeout_sec),
            )
        except Exception as exc:  # pragma: no cover - rede/SSH
            logger.warning("R2: download falhou (%s) — sessão continua", type(exc).__name__)
            return SyncResult(attempted=True, ok=False, detail=type(exc).__name__)
        return self._parse_result(rc, output, LIBRARY_PATHS, "download")

    # ------------------------------------------------------------------- upload
    def _upload_script(self) -> str:
        bucket = self.settings.r2_bucket
        paths = " ".join(SAVES_PATHS)
        return (
            "set -u\n"
            f"CFG={RCLONE_CONFIG_PATH}\n"
            f"BUCKET={bucket}\n"
            f"ROOT={REMOTE_LIBRARY_ROOT}\n"
            'RL="$(command -v rclone 2>/dev/null || true)"\n'
            'if [ -z "$RL" ]; then echo "R2_SYNC_SKIPPED rclone_ausente"; exit 0; fi\n'
            f'for rel in {paths}; do\n'
            '  mkdir -p "$ROOT/$rel"\n'
            '  out=$("$RL" copy "$ROOT/$rel" "r2:$BUCKET/$rel" --config "$CFG" '
            "--transfers 2 --checkers 4 --contimeout 15s --timeout 120s "
            "--retries 2 --low-level-retries 2 --stats 0 --log-level ERROR 2>&1)\n"
            "  rc=$?\n"
            '  echo "$rel rc=$rc"\n'
            "done\n"
            "wait\n"
        )

    async def upload_saves(self, host: str, port: int) -> SyncResult:
        """Envia só os saves (antes do stop/destroy). Nunca apaga a nuvem."""
        if not self.configured:
            return SyncResult(attempted=False, ok=False, detail="R2 não configurado")
        if not await self._ensure_credentials(host, port):
            return SyncResult(attempted=True, ok=False, detail="credenciais não instaladas")
        try:
            rc, output = await self._runner(
                host,
                port,
                self._upload_script(),
                timeout=float(self.settings.r2_upload_timeout_sec),
            )
        except Exception as exc:  # pragma: no cover - rede/SSH
            logger.warning("R2: upload de saves falhou (%s)", type(exc).__name__)
            return SyncResult(attempted=True, ok=False, detail=type(exc).__name__)
        return self._parse_result(rc, output, SAVES_PATHS, "upload de saves")

    # ------------------------------------------------------------------ limpeza
    async def cleanup(self, host: str, port: int) -> None:
        """Remove o rclone.conf do tmpfs da GPU (defesa em profundidade)."""
        try:
            await self._runner(
                host,
                port,
                f"rm -f {RCLONE_CONFIG_PATH}; rmdir /dev/shm/game-jota 2>/dev/null || true",
                timeout=15,
            )
        except Exception:  # pragma: no cover - melhor esforço
            pass
        self._installed_for = None

    # ------------------------------------------------------------------- helpers
    def _parse_result(
        self,
        rc: int,
        output: str,
        expected: tuple[str, ...],
        label: str,
    ) -> SyncResult:
        if "R2_SYNC_SKIPPED" in output:
            logger.warning("R2: %s ignorado — rclone ausente na imagem da GPU", label)
            return SyncResult(attempted=True, ok=False, detail="rclone ausente")
        if rc == 124:
            logger.warning("R2: %s excedeu o tempo limite — sessão continua", label)
            return SyncResult(attempted=True, ok=False, detail="timeout")
        status: dict[str, int] = {}
        for line in output.splitlines():
            match = _RC_LINE_RE.match(line.strip())
            if match:
                status[match.group("path")] = int(match.group("rc"))
        failed = {path: code for path, code in status.items() if code != 0}
        missing = [path for path in expected if path not in status]
        ok = rc == 0 and not failed and not missing
        if ok:
            logger.info("R2: %s concluído (%d caminhos)", label, len(status))
        else:
            logger.warning(
                "R2: %s com falhas (rc=%s status=%s ausentes=%s)",
                label,
                rc,
                failed,
                missing,
            )
        return SyncResult(
            attempted=True,
            ok=ok,
            detail=f"rc={rc} falhas={failed} ausentes={missing}",
        )
