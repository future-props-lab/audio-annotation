"""Explicit business, media and rendering composition owned by this application."""

import importlib
from pathlib import Path

from fpl_annotation.contracts.gateway.routing import RouteCatalog
from fpl_annotation.core_access import CoreAccess as OwnerAccess
from fpl_annotation.identity_clients.authorization import LiveAuthorization
from fpl_annotation.internal import ComponentTransport, create_identity
from fpl_annotation.runtime.http.capability_client import CapabilityClient
from fpl_annotation.settings import Settings

APP_ID = "dsh-audio-annotation"
SERVICE = "annotation"
PORT = 9365
PROJECT_ROOT = Path(__file__).resolve().parents[2]
CONTRACT_ROOT = Path(__file__).resolve().parent / "resources/contracts"
if not CONTRACT_ROOT.is_dir():
    CONTRACT_ROOT = PROJECT_ROOT / "contracts"


def initialize(root):
    from fpl_annotation.owner_access import initialize_auth
    from fpl_annotation.runtime.database.migrations import apply

    initialize_auth(root)
    from fpl_annotation.core_access import initialize as initialize_identity

    initialize_identity(root)
    from fpl_annotation.adapter_store import initialize as initialize_dispatch

    initialize_dispatch(root / "core-dispatch.db")
    for service, module in [(SERVICE, "business"), ("assets", "media"), ("rendering", "rendering")]:
        apply(
            root / service / "service.db",
            service,
            importlib.import_module(
                "fpl_annotation." + module + ".storage.migrations.registry"
            ).MIGRATIONS,
        )


def create_components(root, *, run_worker=True, embedded_core=None):
    from fpl_annotation.assembly.application.application import create_app as business_app
    from fpl_annotation.assembly.media.application import create_app as media_app
    from fpl_annotation.assembly.rendering.application import create_app as rendering_app
    from fpl_annotation.media.clients.retention import RetentionClient
    from fpl_annotation.rendering.settings import RenderingSettings

    if embedded_core is None:
        access = OwnerAccess(root)
    else:
        from .embedded import EmbeddedAccess
        access = EmbeddedAccess(root, embedded_core)
    catalog = RouteCatalog.read(CONTRACT_ROOT / "ownership.json")
    transport = ComponentTransport()
    transport.access = access
    from fpl_annotation.core_peer import CorePeer

    transport.peer = CorePeer(root, access, transport, SERVICE)
    transport.components["identity"] = create_identity(access, catalog)
    credentials = access.state["credentials"]
    peers = access.state["peers"]

    def capability(service):
        return CapabilityClient(
            service=service, credential=credentials[service], catalog=catalog, transport=transport
        )

    def identity(service):
        return LiveAuthorization(
            service=service, credential=credentials[service], transport=transport
        )

    import base64
    import hashlib

    key = base64.urlsafe_b64encode(
        hashlib.sha256(access.state["session_secret"].encode()).digest()
    ).decode()
    media_options = {}
    if SERVICE in {"presentation", "galgame"}:
        media_options[SERVICE + "_archive_key"] = peers["archive"]
    if SERVICE == "thought":
        media_options["thought_upload_result_key"] = peers["archive"]
    transport.components["assets"] = media_app(
        settings=Settings(
            fpl_database_path=str((root / "assets/service.db").resolve()), fpl_secrets_key=key
        ),
        catalog=catalog,
        public_key=access.public_key,
        identity=identity("assets"),
        capabilities=capability("assets"),
        cleanup=run_worker,
        **media_options,
    )
    transport.components["rendering"] = rendering_app(
        settings=RenderingSettings(root / "rendering/service.db"),
        catalog=catalog,
        public_key=access.public_key,
        identity=identity("rendering"),
        capabilities=capability("rendering"),
        run_worker=run_worker,
    )
    from fpl_annotation.core_models import create_models
    from fpl_annotation.core_pool import CorePool

    if embedded_core is None:
        transport.core = CorePool(root, access, "audio-annotation", "录音标注工坊")
    else:
        from .embedded import EmbeddedPool
        transport.core = EmbeddedPool(root, access, embedded_core)
    options = dict(
        state_root=root / SERVICE,
        catalog=catalog,
        public_key=access.public_key,
        credential=credentials[SERVICE],
        transport=transport,
        run_worker=run_worker,
        schema_path=CONTRACT_ROOT / "source-openapi.json",
    )
    if SERVICE in {"presentation", "galgame"}:
        options["archive_key"] = peers["archive"]
    if SERVICE == "thought":
        options.update(
            identity=identity("thought"),
            retention_client=RetentionClient(
                service="thought", credential=credentials["thought"], transport=transport
            ),
            assets_peer_credential=peers["segment_assets"],
            upload_receipt_credential=peers["archive"],
        )
    transport.components[SERVICE] = business_app(**options)

    transport.components["models"] = create_models(root, access, transport.core)
    return access, catalog, transport
