from __future__ import annotations

from abc import ABC, abstractmethod
from dataclasses import dataclass
from typing import Optional


@dataclass
class GpuOffer:
    offer_id: str
    provider: str
    gpu_name: str
    region: str
    dph: float
    reliability: float
    inet_up: float
    inet_down: float
    vcpus: float = 0.0
    ram_gb: float = 0.0
    vram_gb: float = 0.0
    public_ip: str = ""
    ping_ms: Optional[float] = None
    score: Optional[float] = None


@dataclass
class ActiveInstance:
    instance_id: str
    provider: str
    status: str
    gpu_name: str = ""
    region: str = ""
    dph: float = 0.0
    ssh_host: str = ""
    ssh_port: int = 22
    label: str = ""


@dataclass
class AccountBalance:
    provider: str
    credit_usd: float
    active_count: int


def compute_offer_score(offer: GpuOffer, ping_ms: Optional[float] = None) -> float:
    """Deterministic lower-is-better score combining latency, hourly price, and reliability."""
    effective_ping = ping_ms if ping_ms is not None else 180.0
    reliability_penalty = max(0.0, (0.99 - offer.reliability) * 500.0)
    return round(effective_ping * 0.6 + (offer.dph * 1000.0) * 0.4 + reliability_penalty, 2)


class CloudProvider(ABC):
    name: str = "generic"

    @abstractmethod
    async def search_offers(self, region: str, max_dph: float) -> list[GpuOffer]:
        """List rentable GPU offers within max_dph."""

    @abstractmethod
    async def create_instance(self, offer: GpuOffer) -> ActiveInstance:
        """Provision an instance from the selected offer."""

    @abstractmethod
    async def get_instance(self, instance_id: str) -> Optional[ActiveInstance]:
        """Fetch current status and SSH endpoint for an instance."""

    @abstractmethod
    async def destroy_instance(self, instance_id: str) -> bool:
        """Permanently destroy an instance so billing stops immediately."""

    @abstractmethod
    async def pause_instance(self, instance_id: str) -> bool:
        """Stop/pause an instance (stops GPU billing while keeping disk for fast resume)."""

    @abstractmethod
    async def resume_instance(self, instance_id: str) -> bool:
        """Start/resume a previously paused instance."""

    @abstractmethod
    async def list_active(self) -> list[ActiveInstance]:
        """List all currently active/running instances on the account."""

    @abstractmethod
    async def get_balance(self) -> AccountBalance:
        """Return remaining account credit and active instance count."""
