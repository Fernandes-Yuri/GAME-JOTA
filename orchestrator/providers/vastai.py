from __future__ import annotations

import asyncio
import contextlib
import json
import re
from typing import Optional

from orchestrator.config import Settings
from orchestrator.providers.base import (
    AccountBalance,
    ActiveInstance,
    CloudProvider,
    GpuOffer,
    compute_offer_score,
)


async def measure_icmp_ping(ip: str, timeout_s: int = 2) -> Optional[float]:
    """Measure average ICMP ping in milliseconds to a candidate host."""
    if not ip:
        return None
    proc = await asyncio.create_subprocess_exec(
        "ping",
        "-c",
        "2",
        "-W",
        str(timeout_s),
        ip,
        stdout=asyncio.subprocess.PIPE,
        stderr=asyncio.subprocess.DEVNULL,
    )
    try:
        stdout, _ = await asyncio.wait_for(proc.communicate(), timeout=timeout_s * 3)
    except asyncio.TimeoutError:
        proc.kill()
        return None
    if proc.returncode != 0:
        return None
    text = stdout.decode("utf-8", errors="ignore")
    m = re.search(r"rtt min/avg/max/mdev = [\d.]+/([\d.]+)/", text)
    if m:
        return round(float(m.group(1)), 1)
    return None


class VastAIProvider(CloudProvider):
    name = "vastai"

    def __init__(self, settings: Settings) -> None:
        self.settings = settings

    async def _run_vastai(
        self,
        args: list[str],
        stdin_text: Optional[str] = None,
        timeout_s: int = 30,
    ) -> str:
        proc = await asyncio.create_subprocess_exec(
            self.settings.vastai_bin,
            *args,
            stdin=asyncio.subprocess.PIPE if stdin_text is not None else asyncio.subprocess.DEVNULL,
            stdout=asyncio.subprocess.PIPE,
            stderr=asyncio.subprocess.PIPE,
        )
        try:
            stdout, stderr = await asyncio.wait_for(
                proc.communicate(input=stdin_text.encode("utf-8") if stdin_text else None),
                timeout=timeout_s,
            )
        except asyncio.CancelledError:
            # Nunca deixar o CLI vivo/criando instância após cancelar a sessão.
            with contextlib.suppress(ProcessLookupError):
                proc.kill()
            with contextlib.suppress(Exception):
                await proc.wait()
            raise
        except asyncio.TimeoutError:
            with contextlib.suppress(ProcessLookupError):
                proc.kill()
            with contextlib.suppress(Exception):
                await proc.wait()
            raise RuntimeError(f"vastai {' '.join(args[:2])} excedeu {timeout_s}s")
        out = stdout.decode("utf-8", errors="ignore").strip()
        if proc.returncode != 0:
            err = stderr.decode("utf-8", errors="ignore").strip()
            raise RuntimeError(f"vastai {' '.join(args[:2])} failed ({proc.returncode}): {err or out}")
        return out

    async def search_offers(self, region: str, max_dph: float) -> list[GpuOffer]:
        is_vm = self.settings.runtime_mode.lower() == "vm"
        geo_filter = ""
        if region and region.upper() != "ANY":
            geo_filter = f"geolocation={region} "
        vm_filter = "vms_enabled=true " if is_vm else ""
        verified_filter = "verified=true " if self.settings.require_verified else ""
        query = (
            f"{geo_filter}{vm_filter}{verified_filter}rentable=true num_gpus=1 "
            f"reliability>={self.settings.min_reliability} "
            f"inet_up>={self.settings.min_inet_up} "
            f"inet_down>={self.settings.min_inet_down} "
            f"dph<={max_dph}"
        )
        raw = await self._run_vastai(["search", "offers", query, "-o", "dph+", "--raw"])
        rows = json.loads(raw) if raw else []
        offers: list[GpuOffer] = []
        for row in rows[:8]:
            dph = float(row.get("dph_total") or row.get("dph_base") or 99.0)
            if dph > max_dph:
                continue
            offers.append(
                GpuOffer(
                    offer_id=str(row.get("id")),
                    provider=self.name,
                    gpu_name=str(row.get("gpu_name") or "GPU"),
                    region=str(row.get("geolocation") or region),
                    dph=round(dph, 4),
                    reliability=round(float(row.get("reliability") or 0.0), 4),
                    inet_up=round(float(row.get("inet_up") or 0.0), 1),
                    inet_down=round(float(row.get("inet_down") or 0.0), 1),
                    vcpus=float(row.get("cpu_cores_effective") or 0.0),
                    ram_gb=round(float(row.get("cpu_ram") or 0.0) / 1024.0, 1),
                    vram_gb=round(float(row.get("gpu_ram") or 0.0) / 1024.0, 1),
                    public_ip=str(row.get("public_ipaddr") or ""),
                )
            )

        # Measure real ping in parallel on top 5 cheapest offers
        top = offers[:5]
        pings = await asyncio.gather(*(measure_icmp_ping(o.public_ip) for o in top))
        for offer, ping_ms in zip(top, pings):
            offer.ping_ms = ping_ms
            offer.score = compute_offer_score(offer, ping_ms)
        for offer in offers[5:]:
            offer.score = compute_offer_score(offer, None)

        offers.sort(key=lambda o: o.score if o.score is not None else 9999.0)
        return offers

    async def create_instance(self, offer: GpuOffer) -> ActiveInstance:
        if self.settings.runtime_mode.lower() == "vm":
            raw = await self._run_vastai(
                [
                    "create",
                    "instance",
                    offer.offer_id,
                    "--image",
                    self.settings.vm_image,
                    "--disk",
                    str(max(self.settings.disk_gb, 40)),
                    "--ssh",
                    "--direct",
                    "--cancel-unavail",
                    "--label",
                    "game-jota-vm",
                    "--raw",
                ]
            )
            data = json.loads(raw)
            instance_id = str(data.get("new_contract") or "")
            if not instance_id:
                raise RuntimeError(f"Vast.ai VM did not return new_contract: {raw}")
            return ActiveInstance(
                instance_id=instance_id,
                provider=self.name,
                status="created",
                gpu_name=offer.gpu_name,
                region=offer.region,
                dph=offer.dph,
            )

        # No tipo de lançamento SSH o Vast.ai executa o --onstart-cmd e NÃO o
        # ENTRYPOINT da imagem: ele precisa subir o sshd e o console (Selkies +
        # Hub) em background. A imagem já traz openssh-server + xdotool + rclone.
        onstart = (
            "export DEBIAN_FRONTEND=noninteractive; "
            "mkdir -p /run/sshd /var/log/game-jota; "
            "chown root:root /run/sshd; chmod 755 /run/sshd; "
            "ssh-keygen -A >/dev/null 2>&1 || true; "
            "chmod 644 /etc/ssh/ssh_config.d/* 2>/dev/null || true; "
            "if ! pgrep -x sshd >/dev/null 2>&1; then /usr/sbin/sshd 2>/dev/null || true; fi; "
            "if ! pgrep -f '[c]ontainer-entrypoint.sh' >/dev/null 2>&1; then "
            "  unset PUBLIC_KEY SSH_PUBLIC_KEY; "
            "  nohup env -u PUBLIC_KEY -u SSH_PUBLIC_KEY SELKIES_ENABLE_BASIC_AUTH=false "
  "SELKIES_MODE=websockets "
            "  SELKIES_FRAMERATE=60 SELKIES_VIDEO_BITRATE=12000 "
            "  /opt/game-jota/bin/console-entrypoint.sh "
            "  >/var/log/game-jota/console.log 2>&1 </dev/null & "
            "fi"
        )
        raw = await self._run_vastai(
            [
                "create",
                "instance",
                offer.offer_id,
                "--image",
                self.settings.console_image,
                "--disk",
                str(self.settings.disk_gb),
                "--ssh",
                "--direct",
                "--cancel-unavail",
                "--label",
                "game-jota-console",
                "--onstart-cmd",
                onstart,
                "--env",
                "-e SELKIES_ENABLE_BASIC_AUTH=false -e SELKIES_MODE=websockets -e SELKIES_ENABLE_RESIZE=true -e SELKIES_FRAMERATE=60 -e SELKIES_VIDEO_BITRATE=12000",
                "--raw",
            ]
        )
        data = json.loads(raw)
        instance_id = str(data.get("new_contract") or "")
        if not instance_id:
            raise RuntimeError(f"Vast.ai did not return new_contract: {raw}")
        return ActiveInstance(
            instance_id=instance_id,
            provider=self.name,
            status="created",
            gpu_name=offer.gpu_name,
            region=offer.region,
            dph=offer.dph,
        )

    def _parse_instance(self, row: dict) -> ActiveInstance:
        ports = row.get("ports") or {}
        direct_ip = str(row.get("public_ipaddr") or "")
        direct_port_entries = ports.get("22/tcp") or []
        direct_port = str(direct_port_entries[0].get("HostPort", "")) if direct_port_entries else ""
        ssh_host = direct_ip if (direct_ip and direct_port) else str(row.get("ssh_host") or "")
        ssh_port_str = direct_port if (direct_ip and direct_port) else str(row.get("ssh_port") or "22")
        raw_label = row.get("label") or row.get("labels") or ""
        if isinstance(raw_label, list):
            raw_label = ",".join(str(item) for item in raw_label)
        return ActiveInstance(
            instance_id=str(row.get("id")),
            provider=self.name,
            status=str(row.get("actual_status") or "pending"),
            gpu_name=str(row.get("gpu_name") or ""),
            region=str(row.get("geolocation") or ""),
            dph=round(float(row.get("dph_total") or 0.0), 4),
            ssh_host=ssh_host,
            ssh_port=int(ssh_port_str) if ssh_port_str.isdigit() else 22,
            label=str(raw_label),
        )

    async def get_instance(self, instance_id: str) -> Optional[ActiveInstance]:
        raw = await self._run_vastai(["show", "instance", instance_id, "--raw"])
        if not raw:
            return None
        data = json.loads(raw)
        if isinstance(data, list):
            if not data:
                return None
            data = data[0]
        return self._parse_instance(data)

    async def destroy_instance(self, instance_id: str) -> bool:
        await self._run_vastai(["destroy", "instance", instance_id], stdin_text="y\n")
        return True

    async def pause_instance(self, instance_id: str) -> bool:
        await self._run_vastai(["stop", "instance", instance_id])
        return True

    async def resume_instance(self, instance_id: str) -> bool:
        await self._run_vastai(["start", "instance", instance_id])
        return True

    async def list_active(self) -> list[ActiveInstance]:
        raw = await self._run_vastai(["show", "instances", "--raw"])
        rows = json.loads(raw) if raw else []
        return [self._parse_instance(r) for r in rows]

    async def get_balance(self) -> AccountBalance:
        raw_user = await self._run_vastai(["show", "user", "--raw"])
        user = json.loads(raw_user) if raw_user else {}
        active = await self.list_active()
        return AccountBalance(
            provider=self.name,
            credit_usd=round(float(user.get("credit") or 0.0), 4),
            active_count=len(active),
        )
