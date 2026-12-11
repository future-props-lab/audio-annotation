"""Annotation owns documents and the durable outcome of its Assets references."""

from sqlalchemy.orm import DeclarativeBase

from fpl_annotation.media.clients.reference_records import ReferenceMutationFields
from fpl_annotation.business.models import (
    AudioAnnotationDocument,
    AudioAnnotationProject,
    AudioAnnotationWaveform,
)
from fpl_annotation.runtime.database.project_operations import ProjectOperationReceipt


class AnnotationRetentionBase(DeclarativeBase):
    pass


class AnnotationReferenceMutation(ReferenceMutationFields, AnnotationRetentionBase):
    __tablename__ = "annotation_reference_mutations"


MODELS = (
    AudioAnnotationProject,
    AudioAnnotationDocument,
    AudioAnnotationWaveform,
    ProjectOperationReceipt,
    AnnotationReferenceMutation,
)
