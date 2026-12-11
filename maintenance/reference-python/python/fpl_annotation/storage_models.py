"""Explicit table declarations owned by this application and its components."""

import importlib


def models_for(service):
    if service == "rendering":
        from .rendering.storage.service_models import (
            GalgameExportJob,
            MotionRenderJob,
            RenderingHistoryManifest,
            RenderingMigrationReceipt,
            VideoExportJob,
            VideoMediaJob,
        )

        return (
            MotionRenderJob,
            VideoMediaJob,
            VideoExportJob,
            GalgameExportJob,
            RenderingHistoryManifest,
            RenderingMigrationReceipt,
        )
    modules = {"annotation": "business", "assets": "media"}
    return importlib.import_module(
        "fpl_annotation." + modules[service] + ".storage.service_models"
    ).MODELS
