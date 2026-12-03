from __future__ import annotations

import asyncio
from typing import Optional

from orchestrator.providers.base import (
    AccountBalance,
    ActiveInstance,
    CloudProvider,
    GpuOffer,
    compute_offer_score,
)


class MockProvider(CloudProvider):
    """Zero-cost provider for automated tests and local dry-run validation."""

    name = "mock"

    def __init__(self) -> None:
        self._instances: dict[str, ActiveInstance] = {}
        self._counter = 1000
        self.credit_usd = 5.88

    async def search_offers(self, region: str, max_dph: float) -> list[GpuOffer]:
        await asyncio.sleep(0.1)
        candidates = [
            GpuOffer(
                offer_id="mock-br-5060ti",
                provider=self.name,
                gpu_name="RTX 5060 Ti (Mock)",
                region="Brazil, BR",
                dph=0.1214,
                reliability=0.985,
                inet_up=420.0,
                inet_down=880.0,
                vcpus=8,
                ram_gb=16.0,
                vram_gb=16.0,
                ping_ms=14.2,
            ),
            GpuOffer(
                offer_id="mock-us-3060",
                provider=self.name,
                gpu_name="RTX 3060 (Mock)",
                region="US-East",
                dph=0.095,
                reliability=0.99,
                inet_up=300.0,
                inet_down=600.0,
                vcpus=8,
                ram_gb=16.0,
                vram_gb=12.0,
                ping_ms=122.0,
            ),
        ]
        filtered = [o for o in candidates if o.dph <= max_dph]
        for o in filtered:
            o.score = compute_offer_score(o, o.ping_ms)
        filtered.sort(key=lambda o: o.score or 9999.0)
        return filtered

    async def create_instance(self, offer: GpuOffer) -> ActiveInstance:
        self._counter += 1
        inst_id = f"mock-{self._counter}"
        inst = ActiveInstance(
            instance_id=inst_id,
            provider=self.name,
            status="running",
            gpu_name=offer.gpu_name,
            region=offer.region,
            dph=offer.dph,
            ssh_host="127.0.0.1",
            ssh_port=22,
        )
        self._instances[inst_id] = inst
        return inst

    async def get_instance(self, instance_id: str) -> Optional[ActiveInstance]:
        return self._instances.get(instance_id)

    async def destroy_instance(self, instance_id: str) -> bool:
        self._instances.pop(instance_id, None)
        return True

    async def pause_instance(self, instance_id: str) -> bool:
        if instance_id in self._instances:
            self._instances[instance_id].status = "exited"
            return True
        return False

    async def resume_instance(self, instance_id: str) -> bool:
        if instance_id in self._instances:
            self._instances[instance_id].status = "running"
            return True
        return False

    async def list_active(self) -> list[ActiveInstance]:
        return list(self._instances.values())

    async def get_balance(self) -> AccountBalance:
        return AccountBalance(
            provider=self.name,
            credit_usd=self.credit_usd,
            active_count=len(self._instances),
        )
