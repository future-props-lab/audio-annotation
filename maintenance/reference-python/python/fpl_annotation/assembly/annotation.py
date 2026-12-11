"""Bind Annotation editing to its request-owned SQLite session."""

from fpl_annotation.business.clients.saved_audio import LocalClips, SegmentRecognition
from fpl_annotation.business.storage.document_edits import SqlDocumentEdits
from fpl_annotation.business.storage.transcription_scope import TranscriptionProjects
from fpl_annotation.business.use_cases.create_project import CreateProject
from fpl_annotation.business.use_cases.delete_project import DeleteProject
from fpl_annotation.business.use_cases.edit_document import EditDocument
from fpl_annotation.business.use_cases.saved_audio import SavedAudio
from fpl_annotation.business.use_cases.transcribe_segment import TranscribeSegment
from fpl_annotation.runtime.ids import new_id
from fpl_annotation.runtime.time import utc_now


def document_editor(request, session, owner):
    projects = request.app.state.annotation_projects(request, session)
    return EditDocument(SqlDocumentEdits(session, owner, projects))


def project_creator(request, session, owner):
    records = request.app.state.annotation_projects(request, session)
    return CreateProject(
        owner=owner,
        inputs=request.app.state.annotation_creation_inputs(request, session, records.sources),
        store=records,
        ids=new_id,
    )


def project_deleter(request, session):
    return DeleteProject(request.app.state.annotation_projects(request, session))


def saved_audio(request, session):
    state = request.app.state
    records = state.annotation_projects(request, session)
    return SavedAudio(
        documents=records,
        clips=LocalClips(
            sources=records.sources,
            release_reads=session.rollback,
            staging=state.annotation_staging,
        ),
        recognition=SegmentRecognition(state.annotation_transcriber(request, session)),
        clock=utc_now,
    )


def segment_transcriber(request, session):
    return TranscribeSegment(
        TranscriptionProjects(session), request.app.state.annotation_executor(request, session)
    )
