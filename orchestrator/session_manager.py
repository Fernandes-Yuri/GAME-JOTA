from __future__ import annotations

import asyncio
import contextlib
import json
import logging
import os
import secrets
import time
from dataclasses import dataclass, field
from typing import Optional

from orchestrator.config import Settings
from orchestrator.input_bridge import InputBridge
from orchestrator.providers.base import ActiveInstance, CloudProvider, GpuOffer
from orchestrator.r2_sync import R2Sync

logger = logging.getLogger("game-jota.session")

STEP_PROGRESS = {
    "IDLE": (0, "Pronto para iniciar"),
    "SEARCHING": (15, "1/5 Buscando melhor GPU (ping + preço)..."),
    "PROVISIONING": (40, "2/5 Reservando GPU e aguardando boot..."),
    "BOOTSTRAPPING": (65, "3/5 Preparando sistema e Selkies..."),
    "TUNNELING": (85, "4/5 Abrindo túnel seguro e ponte de controle..."),
    "READY": (100, "5/5 Pronto! Abrindo tela de jogo..."),
    "PAUSED": (50, "GPU pausada (sem cobrança de GPU). Clique em Retomar para voltar rápido!"),
    "STOPPING": (90, "Encerrando e destruindo GPU com segurança..."),
    "ERROR": (0, "Erro na sessão"),
}


@dataclass
class SessionState:
    stage: str = "IDLE"
    progress: int = 0
    message: str = "Pronto para iniciar"
    session_token: str = field(default_factory=lambda: secrets.token_urlsafe(16))
    instance: Optional[ActiveInstance] = None
    selected_offer: Optional[GpuOffer] = None
    started_at: Optional[float] = None
    paused_at: Optional[float] = None
    last_activity_at: float = field(default_factory=time.time)
    controllers_connected: int = 0
    stream_scheme: str = "https"
    open_game_requested: bool = False
    error: Optional[str] = None


class SessionManager:
    def __init__(self, settings: Settings, provider: CloudProvider) -> None:
        self.settings = settings
        self.provider = provider
        self.state = SessionState()
        self.input_bridge = InputBridge(
            ssh_key=settings.ssh_key,
            mock_mode=settings.mock_mode or provider.name == "mock",
            vm_mode=settings.runtime_mode.lower() == "vm",
        )
        self.r2_sync = R2Sync(settings)
        self._tunnel_proc: Optional[asyncio.subprocess.Process] = None
        self._start_task: Optional[asyncio.Task] = None
        self._watchdog_task: Optional[asyncio.Task] = None
        self._lock = asyncio.Lock()

    def _set_stage(self, stage: str, message: Optional[str] = None, error: Optional[str] = None) -> None:
        progress, default_msg = STEP_PROGRESS.get(stage, (0, stage))
        self.state.stage = stage
        self.state.progress = progress
        self.state.message = message or default_msg
        self.state.error = error
        logger.info("Stage -> %s (%d%%): %s", stage, progress, self.state.message)

    def touch_activity(self) -> None:
        self.state.last_activity_at = time.time()

    def _elapsed_seconds(self, now: float) -> int:
        """Tempo de sessão cobrável: congela enquanto a GPU está PAUSED."""
        if not self.state.started_at:
            return 0
        end_ref = now
        if self.state.stage == "PAUSED" and self.state.paused_at:
            end_ref = self.state.paused_at
        return int(max(0.0, end_ref - self.state.started_at))

    def _apply_paused_time_to_clock(self, now: float) -> None:
        """Desconta o período pausado do relógio ao retomar a GPU."""
        if self.state.paused_at and self.state.started_at:
            self.state.started_at += now - self.state.paused_at
        self.state.paused_at = None

    def validate_token(self, token: str) -> bool:
        return bool(token) and secrets.compare_digest(token, self.state.session_token)

    def snapshot(self, request_host: str = "") -> dict:
        now = time.time()
        elapsed_s = self._elapsed_seconds(now)
        dph = self.state.instance.dph if self.state.instance else (
            self.state.selected_offer.dph if self.state.selected_offer else 0.0
        )
        est_cost = round((elapsed_s / 3600.0) * dph, 4) if elapsed_s > 0 and dph > 0 else 0.0
        base_host = self.settings.public_host or request_host or "localhost"
        host_only = base_host.split(":")[0]
        # A TV/celular falam SEMPRE com o proxy HTTP :8088 do homelab; ele
        # encaminha HTTP/WS para o túnel SSH (localhost) do Selkies.
        stream_url = (
            f"http://{host_only}:{self.settings.stream_port}/"
            if self.state.stage == "READY"
            else None
        )
        scheme = "https" if self.settings.tls_enabled else "http"
        pair_url = f"{scheme}://{host_only}:{self.settings.port}/controller?token={self.state.session_token}"
        return {
            "stage": self.state.stage,
            "progress": self.state.progress,
            "message": self.state.message,
            "error": self.state.error,
            "provider": self.provider.name,
            "mock_mode": self.settings.mock_mode or self.provider.name == "mock",
            "session_token": self.state.session_token,
            "pair_url": pair_url,
            "stream_url": stream_url,
            "open_game_requested": self.state.open_game_requested,
            "stream_upstream_scheme": self.state.stream_scheme,
            "elapsed_sec": elapsed_s,
            "paused_sec": (
                int(now - self.state.paused_at)
                if self.state.stage == "PAUSED" and self.state.paused_at
                else 0
            ),
            "estimated_cost_usd": est_cost,
            "controllers_connected": self.state.controllers_connected,
            "input_events": self.input_bridge.events_processed,
            "last_input": self.input_bridge.last_event,
            "instance": (
                {
                    "id": self.state.instance.instance_id,
                    "gpu": self.state.instance.gpu_name,
                    "region": self.state.instance.region,
                    "dph": self.state.instance.dph,
                    "status": self.state.instance.status,
                }
                if self.state.instance
                else None
            ),
            "ping_ms": self.state.selected_offer.ping_ms if self.state.selected_offer else None,
        }

    async def _list_active_with_retry(
        self, attempts: int = 2, delay_s: float = 0.5
    ) -> Optional[list[ActiveInstance]]:
        """Lista instâncias com retry curto (CLI/API pode falhar na hora)."""
        for attempt in range(1, attempts + 1):
            try:
                return await self.provider.list_active()
            except Exception as exc:
                logger.warning(
                    "Falha ao listar instâncias (tentativa %d/%d): %s",
                    attempt,
                    attempts,
                    exc,
                )
                if attempt < attempts:
                    await asyncio.sleep(delay_s)
        return None

    async def startup_sweep(self) -> list[ActiveInstance]:
        """Destrói instâncias órfãs do GAME-JOTA ao subir (nada pode cobrar em silêncio).

        Uma sessão não sobrevive ao restart do orquestrador (túnel/InputBridge/
        estado são perdidos), então manter a GPU viva só geraria cobrança. Só
        instâncias com label ``game-jota*`` são destruídas; cargas de outros
        labels são apenas reportadas.
        """
        active = await self._list_active_with_retry()
        if active is None:
            logger.warning("Startup sweep: não foi possível listar instâncias — abortado")
            return []
        if not active:
            return []
        ours = [inst for inst in active if str(inst.label).startswith("game-jota")]
        others = [inst for inst in active if inst not in ours]
        if others:
            logger.warning(
                "Startup sweep: %d instância(s) de outros labels NÃO serão tocadas: %s",
                len(others),
                [inst.instance_id for inst in others],
            )
        survivors = list(others)
        if not ours:
            return survivors
        if not self.settings.destroy_orphans_on_start:
            logger.warning(
                "Startup sweep: %d órfã(s) do GAME-JOTA detectada(s) (auto-destroy desligado): %s",
                len(ours),
                [inst.instance_id for inst in ours],
            )
            return active
        for inst in ours:
            try:
                await self.provider.destroy_instance(inst.instance_id)
                logger.warning(
                    "Startup sweep: órfã %s destruída (label=%s)",
                    inst.instance_id,
                    inst.label,
                )
            except Exception as exc:
                logger.error(
                    "Startup sweep: falha ao destruir órfã %s: %s", inst.instance_id, exc
                )
                survivors.append(inst)
        return survivors

    def start_watchdog(self) -> None:
        if self._watchdog_task is None or self._watchdog_task.done():
            self._watchdog_task = asyncio.create_task(self._watchdog_loop())

    async def stop_watchdog(self) -> None:
        if self._watchdog_task and not self._watchdog_task.done():
            self._watchdog_task.cancel()
            try:
                await self._watchdog_task
            except asyncio.CancelledError:
                pass

    async def _watchdog_loop(self) -> None:
        while True:
            await asyncio.sleep(30)
            await self.check_watchdog_once()

    async def check_watchdog_once(self) -> bool:
        if not self.state.instance:
            return False
        now = time.time()
        if self.state.stage == "PAUSED":
            paused_s = now - (self.state.paused_at or now)
            if paused_s >= self.settings.paused_timeout_sec:
                logger.warning(
                    "Watchdog: GPU pausada há %ds (limite %ds). Destruindo instância.",
                    int(paused_s),
                    self.settings.paused_timeout_sec,
                )
                await self.stop_session(reason="Auto-destroy: GPU pausada por tempo demais")
                return True
            return False
        if self.state.stage != "READY":
            return False
        idle_s = now - self.state.last_activity_at
        elapsed_s = (now - self.state.started_at) if self.state.started_at else 0
        if self.state.controllers_connected == 0 and idle_s >= self.settings.idle_timeout_sec:
            logger.warning("Watchdog: idle timeout reached (%ds). Destroying instance.", int(idle_s))
            await self.stop_session(reason="Auto-destroy por ociosidade")
            return True
        if elapsed_s >= self.settings.max_session_sec:
            logger.warning("Watchdog: max session duration reached (%ds). Destroying instance.", int(elapsed_s))
            await self.stop_session(reason="Auto-destroy por teto máximo de sessão")
            return True
        return False

    async def start_session(self, region: Optional[str] = None, max_dph: Optional[float] = None) -> dict:
        async with self._lock:
            if self.state.stage == "PAUSED" and self.state.instance:
                return await self._resume_locked()
            if self.state.stage not in ("IDLE", "ERROR"):
                return self.snapshot()
            self.state.session_token = secrets.token_urlsafe(16)
            self.state.started_at = time.time()
            self.touch_activity()
            self._set_stage("SEARCHING")
            self._start_task = asyncio.create_task(
                self._provision_flow(
                    region=region or self.settings.preferred_region,
                    max_dph=max_dph or self.settings.max_dph,
                )
            )
            return self.snapshot()

    async def pause_session(self) -> dict:
        async with self._lock:
            if not self.state.instance or self.state.stage not in ("READY", "TUNNELING"):
                return self.snapshot()
            await self.input_bridge.close()
            await self._close_stream_tunnel()
            await self._r2_upload_best_effort_for_instance(
                "Pausando GPU — salvando saves no R2"
            )
            await self.provider.pause_instance(self.state.instance.instance_id)
            self.state.instance.status = "exited"
            self.state.open_game_requested = False
            self.state.paused_at = time.time()
            self._set_stage("PAUSED", f"GPU pausada ({self.state.instance.gpu_name}). Cobrança de GPU zerada!")
            return self.snapshot()

    async def resume_session(self) -> dict:
        async with self._lock:
            if not self.state.instance or self.state.stage != "PAUSED":
                return self.snapshot()
            return await self._resume_locked()

    async def _resume_locked(self) -> dict:
        assert self.state.instance is not None
        self._apply_paused_time_to_clock(time.time())
        self.touch_activity()
        self._set_stage("PROVISIONING", f"Retomando GPU pausada ({self.state.instance.gpu_name})...")
        self._start_task = asyncio.create_task(self._resume_flow(self.state.instance))
        return self.snapshot()

    async def _resume_flow(self, inst: ActiveInstance) -> None:
        try:
            await self.provider.resume_instance(inst.instance_id)
            if self.provider.name == "mock":
                await asyncio.sleep(0.15)
                await self.input_bridge.connect("127.0.0.1", 22)
                self._set_stage("READY")
                return
            for attempt in range(1, 30):
                current = await self.provider.get_instance(inst.instance_id)
                if current:
                    self.state.instance = current
                    if current.status == "running" and current.ssh_host and current.ssh_port:
                        break
                self._set_stage("PROVISIONING", f"Retomando GPU ({attempt}/30, status={current.status if current else 'pending'})...")
                await asyncio.sleep(4)
            else:
                raise RuntimeError("Timeout retomando instância pausada")
            ssh_host = self.state.instance.ssh_host
            ssh_port = self.state.instance.ssh_port
            self._set_stage("BOOTSTRAPPING", "Reconectando Selkies na GPU retomada...")
            for attempt in range(1, 20):
                if await self._probe_remote_selkies(ssh_host, ssh_port):
                    break
                await asyncio.sleep(4)
            else:
                raise RuntimeError("Timeout aguardando Selkies após retomar")
            await self._r2_install_best_effort(ssh_host, ssh_port)
            self._set_stage("TUNNELING", "Reabrindo túnel seguro e ponte de controle...")
            await self._open_stream_tunnel(ssh_host, ssh_port)
            await self.input_bridge.connect(ssh_host, ssh_port)
            self.touch_activity()
            self._set_stage("READY", f"5/5 Retomado! {self.state.instance.gpu_name}")
        except Exception as exc:
            logger.exception("Resume flow failed: %s", exc)
            self._set_stage("ERROR", f"Falha ao retomar GPU: {exc}", error=str(exc))

    async def _provision_flow(self, region: str, max_dph: float) -> None:
        try:
            # Step 1: Search offers (preferred region -> US -> CA -> ANY for VM mode)
            offers = await self.provider.search_offers(region, max_dph)
            if not offers and region.upper() != "US":
                self._set_stage("SEARCHING", "Sem vaga em BR — buscando melhor VM/GPU em US/CA...")
                offers = await self.provider.search_offers("US", max_dph)
            if not offers and self.settings.runtime_mode.lower() == "vm":
                offers = await self.provider.search_offers("CA", max_dph)
            if not offers and self.settings.runtime_mode.lower() == "vm":
                offers = await self.provider.search_offers("ANY", max_dph)
            if not offers:
                self._set_stage("ERROR", "Nenhuma GPU disponível dentro do teto de preço.", error="NO_OFFERS")
                self.state.started_at = None
                return

            best = offers[0]
            self.state.selected_offer = best
            ping_txt = f"{best.ping_ms} ms" if best.ping_ms is not None else "n/a"
            self._set_stage(
                "PROVISIONING",
                f"2/5 Reservando {best.gpu_name} ({best.region}, ${best.dph}/hr, ping {ping_txt})...",
            )

            # Step 2: Create instance
            inst = await self.provider.create_instance(best)
            self.state.instance = inst

            if self.provider.name == "mock":
                await asyncio.sleep(0.2)
                self._set_stage("BOOTSTRAPPING")
                await asyncio.sleep(0.2)
                self._set_stage("TUNNELING")
                await self.input_bridge.connect("127.0.0.1", 22)
                await asyncio.sleep(0.2)
                self._set_stage("READY")
                return

            # Wait for running + SSH host/port
            for attempt in range(1, 45):
                current = await self.provider.get_instance(inst.instance_id)
                if current:
                    self.state.instance = current
                    if current.status == "running" and current.ssh_host and current.ssh_port:
                        break
                self._set_stage(
                    "PROVISIONING",
                    f"2/5 Aguardando GPU subir ({attempt}/45, status={current.status if current else 'pending'})...",
                )
                await asyncio.sleep(5)
            else:
                raise RuntimeError("Timeout aguardando instância ficar running")

            # Step 3: Wait for SSH & bootstrap (VM mode vs Container mode)
            ssh_host = self.state.instance.ssh_host
            ssh_port = self.state.instance.ssh_port
            if self.settings.runtime_mode.lower() == "vm":
                self._set_stage("BOOTSTRAPPING", "3/5 Aguardando SSH da VM real...")
                for attempt in range(1, 25):
                    if await self._probe_ssh_ready(ssh_host, ssh_port):
                        break
                    self._set_stage("BOOTSTRAPPING", f"3/5 Aguardando SSH da VM ({attempt}/24)...")
                    await asyncio.sleep(5)
                else:
                    raise RuntimeError("Timeout aguardando SSH da VM")
                self._set_stage("BOOTSTRAPPING", "3/5 Executando bootstrap universal (Docker + Selkies + Sober em RAM)...")
                await self._run_vm_bootstrap(ssh_host, ssh_port)
            else:
                # Ordem exigida na Fase 3: SSH -> credenciais em runtime -> R2
                # -> Selkies/túnel. O R2 é best-effort: nunca impede a sessão.
                self._set_stage("BOOTSTRAPPING", "3/5 Aguardando SSH da GPU...")
                for attempt in range(1, 25):
                    if await self._probe_ssh_ready(ssh_host, ssh_port):
                        break
                    self._set_stage("BOOTSTRAPPING", f"3/5 Aguardando SSH da GPU ({attempt}/24)...")
                    await asyncio.sleep(5)
                else:
                    raise RuntimeError("Timeout aguardando SSH da GPU")
                await self._r2_download_best_effort(ssh_host, ssh_port)
                self._set_stage("BOOTSTRAPPING", "3/5 Aguardando Selkies iniciar na GPU...")
                for attempt in range(1, 25):
                    ok = await self._probe_remote_selkies(ssh_host, ssh_port)
                    if ok:
                        break
                    self._set_stage("BOOTSTRAPPING", f"3/5 Preparando Selkies na GPU ({attempt}/24)...")
                    await asyncio.sleep(5)
                else:
                    raise RuntimeError("Timeout aguardando Selkies responder na porta 8080")

            # Step 4: Open SSH tunnel (:stream_port -> 127.0.0.1:8080) + InputBridge
            self._set_stage("TUNNELING", "4/5 Abrindo túnel seguro e ponte de controle...")
            await self._open_stream_tunnel(ssh_host, ssh_port)
            await self.input_bridge.connect(ssh_host, ssh_port)

            if self._should_launch_sober():
                self._set_stage("TUNNELING", "4/5 Instalando e abrindo Sober (Roblox) em tela cheia...")
                await self._bootstrap_sober_remote(ssh_host, ssh_port)

            # Step 5: Ready!
            self.state.open_game_requested = False
            self.touch_activity()
            self._set_stage("READY", f"5/5 Pronto! {best.gpu_name} ({best.region}, ${best.dph}/hr)")
        except asyncio.CancelledError:
            raise
        except Exception as exc:
            logger.exception("Provision flow failed: %s", exc)
            self._set_stage("ERROR", f"Falha ao preparar GPU: {exc}", error=str(exc))
            if self.state.instance:
                await self._r2_upload_best_effort_for_instance(
                    "Falha na preparação — salvando saves antes de destruir"
                )
                try:
                    await self.provider.destroy_instance(self.state.instance.instance_id)
                except Exception:
                    pass
                self.state.instance = None
            await self._destroy_orphans_best_effort()
            self.state.started_at = None

    def _should_launch_sober(self) -> bool:
        """Sober só no modo container/VM quando pedido explicitamente."""
        return (
            self.settings.runtime_mode.lower() != "vm"
            and self.settings.auto_launch_app.strip().lower() == "sober"
        )

    # ------------------------------------------------------------------- R2 ---
    @property
    def _r2_eligible(self) -> bool:
        return (
            self.settings.runtime_mode.lower() != "vm"
            and self.r2_sync.configured
        )

    async def _r2_install_best_effort(self, ssh_host: str, ssh_port: int) -> None:
        if not self._r2_eligible:
            return
        try:
            await self.r2_sync.install_credentials(ssh_host, ssh_port)
        except Exception as exc:
            logger.warning("R2: instalação de credenciais falhou (%s)", type(exc).__name__)

    async def _r2_download_best_effort(self, ssh_host: str, ssh_port: int) -> None:
        if not self._r2_eligible:
            if self.settings.runtime_mode.lower() == "vm":
                logger.info("R2: modo VM não usa sincronização de biblioteca")
            return
        self._set_stage(
            "BOOTSTRAPPING",
            "3/5 Baixando roms, firmware e saves do R2 (download paralelo)...",
        )
        try:
            result = await self.r2_sync.download_library(ssh_host, ssh_port)
        except Exception as exc:
            logger.warning("R2: download falhou (%s) — sessão continua", type(exc).__name__)
            return
        if result.skipped:
            logger.info("R2: download ignorado (bucket/credenciais ausentes)")
        elif not result.ok:
            logger.warning("R2: download incompleto (%s) — sessão continua", result.detail)

    async def _r2_upload_best_effort(self, ssh_host: str, ssh_port: int, reason: str) -> None:
        if not self._r2_eligible:
            return
        self._set_stage("STOPPING", reason)
        try:
            result = await self.r2_sync.upload_saves(ssh_host, ssh_port)
            if result.skipped:
                logger.info("R2: upload de saves ignorado (bucket/credenciais ausentes)")
            elif not result.ok:
                logger.warning("R2: upload de saves incompleto (%s)", result.detail)
        except Exception as exc:
            logger.warning("R2: upload de saves falhou (%s)", type(exc).__name__)
        finally:
            await self.r2_sync.cleanup(ssh_host, ssh_port)

    async def _r2_upload_best_effort_for_instance(self, reason: str) -> None:
        inst = self.state.instance
        if inst is None or not inst.ssh_host or not inst.ssh_port:
            return
        await self._r2_upload_best_effort(inst.ssh_host, inst.ssh_port, reason)

    async def _probe_ssh_ready(self, ssh_host: str, ssh_port: int) -> bool:
        proc = await asyncio.create_subprocess_exec(
            "ssh",
            "-i",
            self.settings.ssh_key,
            "-o",
            "StrictHostKeyChecking=no",
            "-o",
            "UserKnownHostsFile=/dev/null",
            "-o",
            "ConnectTimeout=5",
            "-p",
            str(ssh_port),
            f"root@{ssh_host}",
            "echo SSH_OK",
            stdout=asyncio.subprocess.PIPE,
            stderr=asyncio.subprocess.DEVNULL,
        )
        try:
            stdout, _ = await asyncio.wait_for(proc.communicate(), timeout=10)
        except asyncio.TimeoutError:
            proc.kill()
            return False
        return proc.returncode == 0 and "SSH_OK" in stdout.decode("utf-8", errors="ignore")

    async def _run_vm_bootstrap(self, ssh_host: str, ssh_port: int) -> None:
        script_path = self.settings.bootstrap_vm_script
        if not script_path.exists():
            raise RuntimeError(f"bootstrap-vm.sh não encontrado em {script_path}")
        script_bytes = script_path.read_bytes()
        proc = await asyncio.create_subprocess_exec(
            "ssh",
            "-i",
            self.settings.ssh_key,
            "-o",
            "StrictHostKeyChecking=no",
            "-o",
            "UserKnownHostsFile=/dev/null",
            "-o",
            "ServerAliveInterval=15",
            "-p",
            str(ssh_port),
            f"root@{ssh_host}",
            f"SELKIES_IMAGE={self.settings.selkies_image} GAME_JOTA_AUTO_LAUNCH={self.settings.auto_launch_app} bash -s",
            stdin=asyncio.subprocess.PIPE,
            stdout=asyncio.subprocess.PIPE,
            stderr=asyncio.subprocess.STDOUT,
        )
        stdout, _ = await asyncio.wait_for(proc.communicate(input=script_bytes), timeout=360)
        out_txt = stdout.decode("utf-8", errors="ignore")
        logger.info("VM bootstrap rc=%s tail=%s", proc.returncode, out_txt[-300:].replace("\n", " | "))
        if "SELKIES_READY_HTTPS" in out_txt:
            self.state.stream_scheme = "https"
        elif "SELKIES_READY_HTTP" in out_txt:
            self.state.stream_scheme = "http"
        if proc.returncode != 0 or ("SELKIES_READY_HTTPS" not in out_txt and "SELKIES_READY_HTTP" not in out_txt):
            raise RuntimeError(f"Bootstrap da VM falhou (rc={proc.returncode})")

    async def _probe_remote_selkies(self, ssh_host: str, ssh_port: int) -> bool:
        cmd = (
            "c1=$(curl -sk -o /dev/null -w '%{http_code}' --max-time 2 http://127.0.0.1:8080/ 2>/dev/null); "
            "c2=$(curl -sk -o /dev/null -w '%{http_code}' --max-time 2 https://127.0.0.1:8080/ 2>/dev/null); "
            "if [ \"$c2\" = \"200\" ]; then echo \"READY_HTTPS\"; exit 0; fi; "
            "if [ \"$c1\" = \"200\" ]; then echo \"READY_HTTP\"; exit 0; fi; "
            "if [ -x /etc/container-entrypoint.sh ] && ! pgrep -f '[c]ontainer-entrypoint.sh' >/dev/null 2>&1; then "
            "  unset PUBLIC_KEY SSH_PUBLIC_KEY; "
            "  nohup env -u PUBLIC_KEY -u SSH_PUBLIC_KEY SELKIES_ENABLE_BASIC_AUTH=false "
            "  SELKIES_FRAMERATE=60 SELKIES_VIDEO_BITRATE=8000 /etc/container-entrypoint.sh "
            "  >/var/log/selkies-container.log 2>&1 </dev/null & "
            "  echo \"STARTED_SELKIES($c1/$c2)\"; "
            "else echo \"WAITING($c1/$c2) log=$(tail -n 1 /var/log/selkies-container.log 2>/dev/null | tr -dc '[:print:]' | cut -c1-120)\"; fi"
        )
        proc = await asyncio.create_subprocess_exec(
            "ssh",
            "-i",
            self.settings.ssh_key,
            "-o",
            "StrictHostKeyChecking=no",
            "-o",
            "UserKnownHostsFile=/dev/null",
            "-o",
            "ConnectTimeout=5",
            "-p",
            str(ssh_port),
            f"root@{ssh_host}",
            cmd,
            stdout=asyncio.subprocess.PIPE,
            stderr=asyncio.subprocess.PIPE,
        )
        try:
            stdout, stderr = await asyncio.wait_for(proc.communicate(), timeout=12)
        except asyncio.TimeoutError:
            proc.kill()
            logger.info("Probe Selkies timeout on %s:%s", ssh_host, ssh_port)
            return False
        out_txt = stdout.decode("utf-8", errors="ignore").strip()
        err_txt = stderr.decode("utf-8", errors="ignore").strip().splitlines()
        last_err = err_txt[-1] if err_txt else ""
        logger.info("Probe Selkies rc=%s out=%s err=%s", proc.returncode, out_txt, last_err)
        if proc.returncode == 0 and "READY_HTTPS" in out_txt:
            self.state.stream_scheme = "https"
            return True
        if proc.returncode == 0 and "READY_HTTP" in out_txt:
            self.state.stream_scheme = "http"
            return True
        return False

    async def _open_stream_tunnel(self, ssh_host: str, ssh_port: int) -> None:
        await self._close_stream_tunnel()
        # Túnel escuta SÓ em localhost: o proxy HTTP :8088 é a única porta
        # exposta na LAN (e sobrevive ao ciclo da sessão).
        self._tunnel_proc = await asyncio.create_subprocess_exec(
            "ssh",
            "-i",
            self.settings.ssh_key,
            "-o",
            "StrictHostKeyChecking=no",
            "-o",
            "UserKnownHostsFile=/dev/null",
            "-o",
            "ServerAliveInterval=15",
            "-o",
            "ServerAliveCountMax=3",
            "-o",
            "ExitOnForwardFailure=yes",
            "-N",
            "-L",
            f"127.0.0.1:{self.settings.stream_tunnel_port}:127.0.0.1:8080",
            "-p",
            str(ssh_port),
            f"root@{ssh_host}",
            stdout=asyncio.subprocess.DEVNULL,
            stderr=asyncio.subprocess.DEVNULL,
        )
        self._write_stream_target()

    # ------------------------------------------------------------------ proxy ---
    def _stream_target_payload(self) -> dict:
        scheme = self.state.stream_scheme
        if scheme not in ("http", "https"):
            scheme = "http"
        return {
            "scheme": scheme,
            "host": "127.0.0.1",
            "port": self.settings.stream_tunnel_port,
        }

    def _write_stream_target(self) -> None:
        """Publica no filesystem local (sem segredos) o alvo do proxy :8088."""
        path = self.settings.stream_target_file
        try:
            path.parent.mkdir(parents=True, exist_ok=True)
            tmp = path.with_name(path.name + ".tmp")
            tmp.write_text(json.dumps(self._stream_target_payload()), encoding="utf-8")
            os.replace(tmp, path)
            logger.info("Alvo do proxy gravado em %s", path)
        except OSError as exc:
            logger.warning("Falha ao gravar stream-target do proxy: %s", exc)

    def _clear_stream_target(self) -> None:
        try:
            self.settings.stream_target_file.unlink()
        except FileNotFoundError:
            pass
        except OSError as exc:
            logger.warning("Falha ao remover stream-target: %s", exc)

    async def _bootstrap_sober_remote(self, ssh_host: str, ssh_port: int) -> None:
        """Install and launch Sober (Roblox) in fullscreen on DISPLAY=:20 (best-effort)."""
        script = (
            "export DEBIAN_FRONTEND=noninteractive; "
            "apt-get update -qq && apt-get install -y -qq flatpak libwebkitgtk-6.0-4 libadwaita-1-0 >/dev/null 2>&1 || true; "
            "mkdir -p /tmp/sober-flatpak /tmp/sober-data /dev/shm/game-jota-session/app-config/sober /dev/shm/game-jota-session/app-cache; "
            "export XDG_DATA_HOME=/tmp/sober-flatpak; "
            "flatpak remote-add --user --if-not-exists flathub https://dl.flathub.org/repo/flathub.flatpakrepo >/dev/null 2>&1 || true; "
            "flatpak install --user -y --noninteractive flathub org.vinegarhq.Sober >/dev/null 2>&1 || true; "
            "APP=/tmp/sober-flatpak/flatpak/app/org.vinegarhq.Sober/x86_64/stable/active/files; "
            "RT=/tmp/sober-flatpak/flatpak/runtime/org.gnome.Platform/x86_64/51/active/files; "
            "if [ ! -f /.flatpak-info ]; then printf '[Application]\\nname=org.vinegarhq.Sober\\nruntime=runtime/org.gnome.Platform/x86_64/51\\n\\n[Instance]\\ninstance-id=123456789\\nflatpak-version=1.16.0\\napp-path=%s\\nruntime-path=%s\\n\\n[Context]\\nshared=network;ipc;\\nsockets=x11;wayland;fallback-x11;pulseaudio;\\ndevices=dri;all;\\nfeatures=devel;\\n' \"$APP\" \"$RT\" > /.flatpak-info; fi; "
            "if [ ! -f /dev/shm/game-jota-session/app-config/sober/config.json ]; then printf '{\"allow_gamepad_permission\":true,\"use_opengl\":true,\"enable_hidpi\":true,\"use_libsecret\":false}\\n' > /dev/shm/game-jota-session/app-config/sober/config.json; fi; "
            "DISPLAY=:20 xhost +local: >/dev/null 2>&1 || true; "
            "if unshare -r true 2>/dev/null; then "
            "  nohup env DISPLAY=:20 XDG_CONFIG_HOME=/dev/shm/game-jota-session/app-config XDG_CACHE_HOME=/dev/shm/game-jota-session/app-cache flatpak run org.vinegarhq.Sober >/tmp/sober-auto.log 2>&1 </dev/null & "
            "elif [ -x \"$APP/bin/sober\" ]; then "
            "  nohup env -u LD_PRELOAD DISPLAY=:20 FLATPAK_ID=org.vinegarhq.Sober XDG_DATA_HOME=/tmp/sober-data XDG_CONFIG_HOME=/dev/shm/game-jota-session/app-config XDG_CACHE_HOME=/dev/shm/game-jota-session/app-cache XDG_RUNTIME_DIR=/tmp/runtime-ubuntu PATH=\"$APP/bin:$PATH\" LD_LIBRARY_PATH=\"$APP/lib\" \"$APP/bin/sober\" >/tmp/sober-auto.log 2>&1 </dev/null & "
            "fi; "
            "sleep 3; DISPLAY=:20 xdotool search --onlyvisible --name 'Sober|Roblox' windowactivate key F11 >/dev/null 2>&1 || true"
        )
        proc = await asyncio.create_subprocess_exec(
            "ssh",
            "-i",
            self.settings.ssh_key,
            "-o",
            "StrictHostKeyChecking=no",
            "-o",
            "UserKnownHostsFile=/dev/null",
            "-o",
            "ConnectTimeout=10",
            "-p",
            str(ssh_port),
            f"root@{ssh_host}",
            script,
            stdout=asyncio.subprocess.DEVNULL,
            stderr=asyncio.subprocess.DEVNULL,
        )
        try:
            await asyncio.wait_for(proc.communicate(), timeout=120)
        except asyncio.TimeoutError:
            proc.kill()
            logger.warning("Sober remote bootstrap timed out (continuing to READY)")

    async def _close_stream_tunnel(self) -> None:
        if self._tunnel_proc is not None:
            try:
                self._tunnel_proc.terminate()
                await asyncio.wait_for(self._tunnel_proc.wait(), timeout=3)
            except Exception:
                try:
                    self._tunnel_proc.kill()
                except Exception:
                    pass
            finally:
                self._tunnel_proc = None
        self._clear_stream_target()

    async def stop_session(self, reason: str = "Encerrado pelo usuário") -> dict:
        async with self._lock:
            if self._start_task and not self._start_task.done():
                self._start_task.cancel()
                with contextlib.suppress(asyncio.CancelledError):
                    await self._start_task
            self._set_stage("STOPPING", f"{reason} — destruindo GPU...")
            await self.input_bridge.close()
            await self._close_stream_tunnel()
            await self._r2_upload_best_effort_for_instance(
                f"{reason} — sincronizando saves com o R2"
            )

            if self.state.instance:
                try:
                    await self.provider.destroy_instance(self.state.instance.instance_id)
                except Exception as exc:
                    logger.error("Failed to destroy instance %s: %s", self.state.instance.instance_id, exc)
                self.state.instance = None

            await self._destroy_orphans_best_effort()

            self.state.selected_offer = None
            self.state.started_at = None
            self.state.paused_at = None
            self.state.open_game_requested = False
            self.state.session_token = secrets.token_urlsafe(16)
            self._set_stage("IDLE", "GPU destruída. Pronto para nova sessão.")
            return self.snapshot()

    async def _destroy_orphans_best_effort(self) -> list[str]:
        """Destrói instâncias do GAME-JOTA que sobraram de um cancelamento.

        Só considera labels do próprio projeto (``game-jota*``); nunca toca em
        outras cargas do usuário. Executado no stop e no caminho de erro.
        """
        active = await self._list_active_with_retry()
        if active is None:
            return []
        destroyed: list[str] = []
        for inst in active:
            if not str(inst.label).startswith("game-jota"):
                continue
            try:
                await self.provider.destroy_instance(inst.instance_id)
                destroyed.append(inst.instance_id)
                logger.warning(
                    "Sweep: instância órfã %s destruída (label=%s)",
                    inst.instance_id,
                    inst.label,
                )
            except Exception as exc:
                logger.error("Sweep: falha ao destruir órfã %s: %s", inst.instance_id, exc)
        return destroyed

    async def panic_destroy_all(self) -> dict:
        await self.stop_session(reason="Botão de pânico acionado")
        destroyed: list[str] = []
        for inst in await self.provider.list_active():
            try:
                await self.provider.destroy_instance(inst.instance_id)
                destroyed.append(inst.instance_id)
            except Exception as exc:
                logger.error("Panic destroy failed for %s: %s", inst.instance_id, exc)
        return {"destroyed_extra": destroyed, "status": self.snapshot()}
