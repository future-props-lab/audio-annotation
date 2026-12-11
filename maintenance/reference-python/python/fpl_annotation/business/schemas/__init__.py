"""Audio annotation document and operation schemas."""

from fpl_annotation.business.schemas.document import (
    STABLE_ID_PATTERN,
    AudioAnnotationDocumentOut,
    AudioAnnotationDocumentPutIn,
    AudioAnnotationImportIn,
    AudioAnnotationProjectCreateIn,
    AudioAnnotationProjectListOut,
    AudioAnnotationProjectOut,
    AudioAnnotationProjectPatchIn,
    AudioAnnotationSegmentTranscriptionOut,
    AudioAnnotationTranscriptionImportIn,
    AudioAnnotationWaveformOut,
    AudioAnnotationWaveformPutIn,
)
from fpl_annotation.business.schemas.operations import (
    AnnotationOperationsIn,
    SavedSegmentTranscriptionIn,
)

__all__ = [
    "STABLE_ID_PATTERN",
    "AnnotationOperationsIn",
    "AudioAnnotationDocumentOut",
    "AudioAnnotationDocumentPutIn",
    "AudioAnnotationImportIn",
    "AudioAnnotationProjectCreateIn",
    "AudioAnnotationProjectListOut",
    "AudioAnnotationProjectOut",
    "AudioAnnotationProjectPatchIn",
    "AudioAnnotationSegmentTranscriptionOut",
    "AudioAnnotationTranscriptionImportIn",
    "AudioAnnotationWaveformOut",
    "AudioAnnotationWaveformPutIn",
    "SavedSegmentTranscriptionIn",
]
