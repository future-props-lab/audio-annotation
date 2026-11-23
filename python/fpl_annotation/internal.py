"""Private component transport and bounded owner authorization; never HTTP-mounted."""

import secrets

import httpx
from fastapi import FastAPI, HTTPException, Request
from fastapi.responses import JSONResponse

from fpl_annotation.contracts.asset_library.retention_authority import (
    RetentionRequest,
)
from fpl_annotation.contracts.identity.delegation import RequestGrant, permitted
from fpl_annotation.contracts.identity.principal import StudioPrincipal
from fpl_annotation.contracts.identity.route_permissions import route_permission


class ComponentTransport(httpx.AsyncBaseTransport):
    """Logical compatibility hosts resolve only to explicitly assembled ASGI components."""

    def __init__(self):
        self.components = {}

    async def handle_async_request(self, request):
        component = self.components.get(request.url.host)
        if component is None and getattr(self, "peer", None) is not None:
            response = await self.peer.external(request)
            if response is not None:
                return response
        if component is None:
            return httpx.Response(
                503,
                json={
                    "code": "component_unavailable",
                    "message": "所需的应用或 Core 能力尚未连接。",
                },
                request=request,
            )
        return await httpx.ASGITransport(app=component).handle_async_request(request)


def create_identity(access, catalog):
    app = FastAPI(docs_url=None, redoc_url=None, openapi_url=None)
    app.state.access = access
    app.state.identity_options = {
        "service_credentials": access.state["credentials"],
        "private_key": access.private_key,
        "key_id": "owner-v1",
    }
    app.state.service_catalog = catalog

    def component(request, service):
        expected = access.state["credentials"].get(service)
        if not expected or not secrets.compare_digest(
            request.headers.get("authorization", ""), "Bearer " + expected
        ):
            raise HTTPException(403, "component_credential_required")

    def verified(body, *, durable=False):
        actor = access.verify(
            body["assertion"], body["service"], body["method"], body["path"], durable=durable
        )
        permission = route_permission(body["method"], body["path"])
        principal = StudioPrincipal(
            actor.user_id,
            False,
            actor.auth_kind,
            frozenset(actor.scopes),
            actor.platform_role,
            actor.session_id,
        )
        if permission is None or not (
            principal.allows(permission)
            or (
                permission == "community.access"
                and principal.auth_kind == "session"
                and principal.permits("studio:read")
            )
        ):
            raise HTTPException(403, "insufficient_permission")
        return actor

    @app.post("/_internal/v1/authorization/delegate")
    async def delegate(request: Request):
        body = await request.json()
        assertion = body.pop("assertion")
        grant = RequestGrant(**body)
        component(request, grant.caller)
        if not permitted(grant, catalog):
            raise HTTPException(403, "delegation_denied")
        actor = verified(
            dict(
                assertion=assertion,
                service=grant.caller,
                method=grant.source_method,
                path=grant.source_path,
            ),
            durable=grant.purpose.startswith("galgame.transcription"),
        )
        if not await access.active_async(actor):
            raise HTTPException(401, "source_authority_revoked")
        return {
            "assertion": access.assertion(
                actor, grant.target_service, grant.target_method, grant.target_path
            )
        }

    @app.post("/_internal/v1/authorization/live")
    async def live(request: Request):
        body = await request.json()
        component(request, body["service"])
        try:
            actor = (
                access.verify(
                    body["assertion"], body["service"], body["method"], body["path"], durable=True
                )
                if body["path"].startswith("/_internal/v1/")
                else verified(body, durable=True)
            )
            return {"active": await access.active_async(actor)}
        except Exception:
            return {"active": False}

    @app.post("/_internal/v1/tasks/authorize")
    async def task_authority(request: Request):
        body = await request.json()
        component(request, body["service"])
        return {
            "allowed": await access.task_account(body.get("owner_user_id"), body.get("permission")),
            "revision": 1,
        }

    @app.post("/_internal/v1/asset-retention/authorize")
    async def retention(request: Request):
        from fpl_annotation.retention_policy import RetentionAuthorization

        body = RetentionRequest.model_validate(await request.json())
        token = await RetentionAuthorization(app.state).issue(
            body, request.headers.get("authorization", "").removeprefix("Bearer ")
        )
        return {"authority": token}

    @app.post("/_internal/v1/asset-retention/check")
    async def retention_check(request: Request):
        from fpl_annotation.retention_policy import RetentionAuthorization

        body = await request.json()
        active = await RetentionAuthorization(app.state).can_prepare(
            body["authority"],
            request.headers.get("authorization", "").removeprefix("Bearer "),
            sealed_visual_upload=body.get("sealed_visual_upload", False),
        )
        return {"active": active}

    @app.post("/_internal/v1/thought-account-directory/{digest}")
    async def directory(digest: str, request: Request):
        from fpl_annotation.contracts.identity.claims import verify_context

        actor = verify_context(
            request.headers.get("X-Fpl-Context", ""),
            service="identity",
            method="POST",
            path=request.url.path,
            public_key=access.public_key,
        )
        if not await access.active_async(actor):
            raise HTTPException(401, "account_inactive")
        from fpl_annotation.contracts.identity.account_directory import DirectoryQuery

        query = DirectoryQuery.model_validate(await request.json())
        if query.digest != digest:
            raise HTTPException(403, "directory_scope_mismatch")
        return await access.directory(actor, query.model_dump())

    @app.exception_handler(ValueError)
    async def invalid(request, exc):
        return JSONResponse({"code": "invalid_component_request"}, status_code=422)

    return app
