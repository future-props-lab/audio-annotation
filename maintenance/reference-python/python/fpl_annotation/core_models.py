"""Preserve app model protocols through authenticated public Core tasks and resources."""

import asyncio
import base64
import hashlib
import json
from uuid import uuid4

from fastapi import FastAPI, HTTPException, Request
from fastapi.responses import JSONResponse, StreamingResponse

from fpl_annotation.adapter_store import DispatchStore
from fpl_annotation.contracts.thought_workshop.writing import event as writing_event


def model_identity(connection, model):
    return hashlib.sha256((connection + "\x00" + model).encode()).hexdigest()[:36]


def create_models(root, access, pool):
    app = FastAPI(docs_url=None, redoc_url=None, openapi_url=None)
    from fpl_annotation.core_port import CoreUnavailable

    @app.exception_handler(CoreUnavailable)
    async def unavailable(request, error):
        return JSONResponse(
            {"code": getattr(error, "code", "core_unavailable"), "detail": str(error)},
            status_code=getattr(error, "status", 503),
        )

    ledger = DispatchStore(root / "core-dispatch.db")

    def actor(request):
        return access.verify(
            request.headers.get("x-fpl-context", ""),
            "models",
            request.method,
            request.url.path,
            durable=True,
        )

    async def catalog(current):
        result = await pool.call(current, "model.options", {})
        return {row["id"]: row for row in result["models"]}

    async def selected(current, identity, capability):
        rows = await catalog(current)
        row = rows.get(identity)
        if not row or capability not in row["capabilities"]:
            raise HTTPException(409, {"code": "model_unavailable"})
        return row

    async def upload(current, content, name, mime):
        sha = hashlib.sha256(content).hexdigest()
        started = await pool.call(
            current,
            "resource.upload.begin",
            {"name": name, "mime_type": mime, "byte_size": len(content), "sha256": sha},
        )
        try:
            for offset in range(0, len(content), 1024**2):
                await pool.call(
                    current,
                    "resource.upload.append",
                    {
                        "id": started["id"],
                        "offset": offset,
                        "data_base64": base64.b64encode(
                            content[offset : offset + 1024**2]
                        ).decode(),
                    },
                )
            return await pool.call(current, "resource.upload.finish", {"id": started["id"]})
        except BaseException:
            try:
                await asyncio.wait_for(
                    asyncio.shield(
                        pool.call(current, "resource.upload.abort", {"id": started["id"]})
                    ),
                    5,
                )
            except Exception:
                pass
            raise

    async def submit(
        current, identity, request, content=None, name="segment.wav", mime="audio/wav"
    ):
        fingerprint = hashlib.sha256(
            json.dumps(request, sort_keys=True).encode() + (content or b"")
        ).hexdigest()
        saved = ledger.get(identity, current.user_id)
        if saved:
            if saved["fingerprint"] != fingerprint:
                raise HTTPException(409, {"code": "idempotency_conflict"})
            if not saved["task_id"]:
                raise HTTPException(
                    503,
                    {
                        "code": "core_result_unconfirmed",
                        "message": "Core 提交结果待核对，未自动重提。",
                    },
                )
            return await pool.call(current, "task.get", {"id": saved["task_id"]})
        if content is not None:
            resource = await upload(current, content, name, mime)
            request["resource_ids"] = [resource["id"]]
        claim_fingerprint = fingerprint
        if not ledger.claim(identity, current.user_id, claim_fingerprint):
            raise HTTPException(409, {"code": "dispatch_busy"})
        result = await pool.call(
            current,
            "task.submit",
            {"request_id": identity, "session_id": identity, "kind": "model", **request},
        )
        ledger.bind(identity, current.user_id, result["id"])
        return result

    async def poll(current, task):
        try:
            while task["status"] not in {"completed", "failed", "cancelled", "interrupted"}:
                await asyncio.sleep(0.2)
                task = await pool.call(current, "task.get", {"id": task["id"]})
            if task["status"] != "completed":
                raise HTTPException(
                    502,
                    {
                        "code": "core_task_failed",
                        "message": "识别或写作任务未完成，请核对已有结果。",
                    },
                )
            return task
        except asyncio.CancelledError:
            try:
                await asyncio.wait_for(
                    asyncio.shield(pool.call(current, "task.cancel", {"id": task["id"]})), 5
                )
            except Exception:
                pass
            raise

    @app.get("/_internal/v1/writing/models")
    async def writing_models(request: Request):
        return [
            {"id": row["id"], "label": row["label"]}
            for row in (await catalog(actor(request))).values()
            if "chat" in row["capabilities"]
        ]

    @app.post("/_internal/v1/writing/completions/{note_id}/{digest}")
    async def writing(request: Request, note_id: str, digest: str):
        from fpl_annotation.contracts.thought_workshop.writing import ACTIONS, WritingInput

        body = WritingInput.model_validate(await request.json())
        current = actor(request)
        if body.path != request.url.path:
            raise HTTPException(403, "writing_input_mismatch")
        row = await selected(current, body.model_id, "chat")

        async def events():
            try:
                task = await submit(
                    current,
                    "writing-" + uuid4().hex,
                    {
                        "capability": "chat",
                        "connection_id": row["connection_id"],
                        "model": row["model"],
                        "prompt": ACTIONS[body.action]
                        + "\n"
                        + body.instruction
                        + "\n\n"
                        + body.content,
                    },
                )
                prior = ""
                while True:
                    if task.get("text", "") != prior:
                        text = task.get("text", "")
                        yield writing_event("delta", text=text[len(prior) :])
                        prior = text
                    if task["status"] in {"completed", "failed", "cancelled", "interrupted"}:
                        break
                    await asyncio.sleep(0.2)
                    task = await pool.call(current, "task.get", {"id": task["id"]})
                if task["status"] != "completed":
                    yield writing_event("error", message="写作任务未完成，已有输出已保留。")
                else:
                    yield writing_event("complete")
            except asyncio.CancelledError:
                if "task" in locals():
                    await pool.call(current, "task.cancel", {"id": task["id"]})
                raise

        return StreamingResponse(events(), media_type="text/event-stream")

    @app.post("/_internal/v1/annotation-transcription/{project}/{segment}/{digest}")
    async def segment(request: Request, project: str, segment: str, digest: str):
        from fpl_annotation.contracts.model_service.annotation import HEADER, SegmentInput

        body = SegmentInput.from_header(request.headers.get(HEADER, ""))
        content = await request.body()
        current = actor(request)
        if (
            body.path != request.url.path
            or len(content) != body.byte_size
            or hashlib.sha256(content).hexdigest() != body.sha256
        ):
            raise HTTPException(403, "segment_input_mismatch")
        row = await selected(current, body.model_id, "speech_recognition")
        resolved = await pool.call(
            current,
            "model.transcription-parameters",
            {
                "model_id": body.model_id,
                "parameters": {
                    "language": body.language_tag,
                    "target_language": body.target_language_tag,
                },
                "byte_size": len(content),
                "mode": "annotation",
            },
        )
        task = await poll(
            current,
            await submit(
                current,
                "annotation-" + str(body.attempt_id),
                {
                    "capability": "speech_recognition",
                    "connection_id": row["connection_id"],
                    "model": row["model"],
                    "parameters": resolved["parameters"],
                },
                content,
            ),
        )
        result = task.get("result") or {}
        text = task.get("text", "")
        if resolved["parameters"]["target_language"]:
            translated = [
                str(item.get("translation") or "").strip() for item in result.get("segments", [])
            ]
            if not translated or any((not text for text in translated)):
                raise HTTPException(502, "transcription_translation_missing")
            text = "\n".join(translated)
        if len(text) > 20000:
            raise HTTPException(422, "transcription_result_too_long")
        return {
            "text": text,
            "model_id": body.model_id,
            "requested_language": body.language_tag,
            "resolved_language": resolved["parameters"]["language"],
            "requested_target_language": body.target_language_tag,
            "resolved_target_language": resolved["parameters"]["target_language"],
            "log_id": task["id"],
        }

    @app.get("/_internal/v1/galgame-asr-catalog/{model}")
    async def asr_catalog(request: Request, model: str):
        row = await selected(actor(request), model, "speech_recognition")
        return {
            "provider_id": row["provider_id"],
            "provider_name": row["provider_name"],
            "model_slug": row["model"],
            "byte_limit": row["byte_limit"],
        }

    @app.api_route(
        "/_internal/v1/galgame-asr-attempts/{project}/{task_id}/{digest}", methods=["GET", "POST"]
    )
    async def galgame_asr(request: Request, project: str, task_id: str, digest: str):
        from fpl_annotation.contracts.galgame_workshop.galgame_asr_execution import (
            DESCRIPTION_HEADER,
            AsrInput,
        )

        current = actor(request)
        identity = "galgame-asr-" + task_id
        if request.method == "POST":
            body = AsrInput.from_header(request.headers.get(DESCRIPTION_HEADER, ""))
            content = await request.body()
            if (
                body.path != request.url.path
                or body.byte_size != len(content)
                or hashlib.sha256(content).hexdigest() != body.content_sha256
            ):
                raise HTTPException(403, "asr_original_changed")
            row = await selected(current, body.model_id, "speech_recognition")
            if row["provider_id"] != body.provider_id or row["model"] != body.model_slug:
                raise HTTPException(409, "asr_model_changed")
            resolved = await pool.call(
                current,
                "model.transcription-parameters",
                {
                    "model_id": body.model_id,
                    "parameters": {"language": body.language},
                    "byte_size": len(content),
                    "mode": "galgame",
                },
            )
            task = await submit(
                current,
                identity,
                {
                    "capability": "speech_recognition",
                    "connection_id": row["connection_id"],
                    "model": row["model"],
                    "parameters": resolved["parameters"],
                },
                content,
                body.filename,
                body.mime_type,
            )
        else:
            saved = ledger.get(identity, current.user_id)
            if not saved or not saved["task_id"]:
                return {"status": "unknown", "error": "Core 提交结果待核对。"}
            task = await pool.call(current, "task.get", {"id": saved["task_id"]})
        state = {
            "queued": "running",
            "running": "running",
            "processing": "running",
            "completed": "completed",
            "failed": "failed",
            "cancelled": "failed",
            "interrupted": "unknown",
        }[task["status"]]
        result = task.get("result") or {}
        segments = []
        for item in result.get("segments", []):
            segments.append(
                {
                    "speaker": str(item.get("speaker", "unknown")),
                    "startMs": int(item.get("start_ms", item.get("startMs", 0))),
                    "endMs": int(item.get("end_ms", item.get("endMs", 0))),
                    "text": item.get("text", ""),
                }
            )
        return {
            "status": state,
            "text": task.get("text") if state == "completed" else None,
            "segments": segments,
            "error": None if state != "failed" else "Core 识别任务失败。",
        }

    @app.get("/v1/model-test/transcription-options")
    async def transcription_options(request: Request):
        return (await pool.call(actor(request), "model.options", {}))["transcription"]

    @app.post("/_adapter/reconcile/{identity}")
    async def reconcile_request(identity: str, request: Request):
        return await reconcile(actor(request), identity)

    async def reconcile(current, identity):
        saved = ledger.get(identity, current.user_id)
        if not saved:
            raise HTTPException(404, "dispatch_not_found")
        task = await pool.call(
            current, "task.find", {"request_id": identity, "session_id": identity}
        )
        if task is not None:
            ledger.bind(identity, current.user_id, task["id"])
            return {"status": "confirmed", "task_id": task["id"]}
        return {"status": "unknown", "message": "尚未找到已提交任务，不会自动重提。"}

    app.state.reconcile = reconcile

    @app.get("/v1/model-inference/options")
    async def options(request: Request):
        return {
            "items": [
                {
                    "id": row["id"],
                    "label": row["label"],
                    "modalities": ["transcription"]
                    if "speech_recognition" in row["capabilities"]
                    else ["text"],
                    "parameters": {},
                }
                for row in (await catalog(actor(request))).values()
                if any((cap in row["capabilities"] for cap in ["chat", "speech_recognition"]))
            ]
        }

    return app
