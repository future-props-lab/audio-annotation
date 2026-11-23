"""Standalone Annotation with request-bound Assets and its own project store."""

import json
from contextlib import asynccontextmanager

from fastapi import Depends, FastAPI, HTTPException
from fastapi.exceptions import RequestValidationError
from sqlalchemy import text
from sqlalchemy.exc import OperationalError
from starlette.exceptions import HTTPException as StarletteHTTPException

from fpl_annotation.business.clients.asset_library import Inputs, ProjectReferences
from fpl_annotation.business.clients.creation_inputs import AudioCreationInputs
from fpl_annotation.business.clients.model_service import SegmentTranscription
from fpl_annotation.business.routes import router
from fpl_annotation.business.sources import AudioAnnotationError
from fpl_annotation.business.storage.migrations.registry import MIGRATIONS
from fpl_annotation.business.storage.projects import ProjectRecords
from fpl_annotation.business.storage.service_models import MODELS, AnnotationReferenceMutation
from fpl_annotation.business.transport.galgame_source import router as galgame_source_router
from fpl_annotation.identity_clients.authorization import LiveAuthorization
from fpl_annotation.assembly.annotation import (
    document_editor,
    project_creator,
    project_deleter,
    saved_audio,
    segment_transcriber,
)
from fpl_annotation.http_dependencies import db_session, require_studio_auth
from fpl_annotation.assembly.asset_references import (
    install_reference_runtime,
    reference_lifespan,
)
from fpl_annotation.contracts.gateway.protocol_hash import public_contract
from fpl_annotation.runtime.database.migrations import check
from fpl_annotation.runtime.database.sessions import Database
from fpl_annotation.runtime.http.authentication import SignedIdentity
from fpl_annotation.runtime.http.capability_client import CapabilityClient
from fpl_annotation.runtime.http.problem_details import (
    http_exception_handler,
    revision_conflict_handler,
    storage_operational_error_handler,
    validation_exception_handler,
)
from fpl_annotation.runtime.http.web import attach_web, load_release
from fpl_annotation.runtime.lifecycle.locking import service_lock
from fpl_annotation.runtime.revisions import RevisionConflictError

SERVICE = "annotation"
PAGES = (
    "/apps/audio-annotation",
    "/apps/audio-annotation/",
    "/apps/audio-annotation/projects/{project_id}",
    "/apps/audio-annotation/projects/{project_id}/",
)


def create_app(
    *,
    state_root,
    catalog,
    public_key,
    credential,
    schema_path=None,
    web_root=None,
    transport=None,
    run_worker=True,
):
    database = Database(SERVICE, state_root, models=MODELS)
    capabilities = CapabilityClient(
        service=SERVICE, credential=credential, catalog=catalog, transport=transport
    )
    identity = LiveAuthorization(service=SERVICE, credential=credential, transport=transport)
    staging = database.root / ".staging"

    @asynccontextmanager
    async def lifespan(app):
        with service_lock(database.root):
            try:
                check(database.path, SERVICE, MIGRATIONS)
                if staging.is_symlink():
                    raise ValueError("音频暂存目录不能是符号链接")
                staging.mkdir(exist_ok=True, mode=0o700)
                async with reference_lifespan(app):
                    yield
            finally:
                await identity.close()
                await capabilities.close()
                await database.close()

    app = FastAPI(
        title="FPL Annotation", docs_url=None, redoc_url=None, openapi_url=None, lifespan=lifespan
    )
    app.state.database = database
    app.state.annotation_document_editor = document_editor
    app.state.annotation_project_creator = project_creator
    app.state.annotation_creation_inputs = lambda _request, _session, sources: AudioCreationInputs(
        sources
    )
    app.state.annotation_project_deleter = project_deleter
    app.state.annotation_saved_audio = saved_audio
    app.state.annotation_projects = lambda connection, session: ProjectRecords(
        session,
        sources=Inputs(connection, session, capabilities, staging),
        references=ProjectReferences(connection, session, app.state.reference_mutations),
    )
    app.state.annotation_transcriber = segment_transcriber
    app.state.annotation_executor = lambda connection, _session: SegmentTranscription(
        connection, capabilities
    )
    app.state.annotation_staging = staging
    app.state.identity, app.state.identity_public_key = identity, public_key
    install_reference_runtime(
        app,
        service=SERVICE,
        model=AnnotationReferenceMutation,
        public_key=public_key,
        credential=credential,
        transport=transport,
        run_worker=run_worker,
    )

    async def request_session():
        async with database.sessions() as session:
            yield session

    async def annotation_error(request, exc):
        return await http_exception_handler(
            request, HTTPException(exc.status, {"code": exc.code, "message": str(exc)})
        )

    app.dependency_overrides[db_session] = request_session
    app.add_middleware(SignedIdentity, service=SERVICE, public_key=public_key, catalog=catalog)
    app.add_exception_handler(StarletteHTTPException, http_exception_handler)
    app.add_exception_handler(RequestValidationError, validation_exception_handler)
    app.add_exception_handler(OperationalError, storage_operational_error_handler)
    app.add_exception_handler(RevisionConflictError, revision_conflict_handler)
    app.add_exception_handler(AudioAnnotationError, annotation_error)
    app.include_router(galgame_source_router)
    app.include_router(router, prefix="/v1", dependencies=[Depends(require_studio_auth)])
    if schema_path is not None:
        expected = public_contract(json.loads(schema_path.read_text()), SERVICE, catalog)
        if public_contract(app.openapi(), SERVICE, catalog) != expected:
            raise ValueError("音频标注 API 与发布契约不匹配")
    release = None
    if web_root is not None:
        release = load_release(web_root, SERVICE)
        if schema_path is None or release.api_sha256 != expected:
            raise ValueError("音频标注浏览器版本与发布契约不匹配")
        attach_web(app, release, pages=PAGES)

    @app.get("/health")
    async def health():
        return {"status": "ok", "service": SERVICE}

    @app.get("/ready")
    async def ready():
        if release is None or not app.state.reference_delivery.is_healthy:
            raise HTTPException(503, "annotation_release_or_reference_worker_unavailable")
        async with database.sessions() as session:
            await session.execute(text("SELECT 1"))
        return {"status": "ready", "service": SERVICE, "version": release.build_id}

    return app
