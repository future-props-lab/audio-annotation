import pytest
from fpl_annotation.business.clients.saved_audio import ClipInput
from fpl_annotation.business.sources import AudioAnnotationError
from fpl_annotation.business.use_cases.transcribe_segment import TranscribeSegment, TranscriptionScope

class Projects:

    async def load(self, project_id):
        if project_id != 'owned':
            raise AudioAnnotationError('missing', code='not_found', status=404)
        return TranscriptionScope('alice', 1000)

class Executor:

    def __init__(self, failure=None):
        self.failure, self.calls = (failure, [])

    async def __call__(self, project_id, **parameters):
        self.calls.append((project_id, parameters))
        assert parameters['owner_user_id'] == 'alice'
        assert await parameters['upload'].read() == b'wav'
        if self.failure:
            raise self.failure
        return 'candidate'

@pytest.mark.parametrize('unknown', [False, True])
async def test_transcription_calls_executor_once_and_closes_upload_after_unknown_result(unknown):
    executor = Executor(OSError('unknown provider result') if unknown else None)
    upload = ClipInput(b'wav')
    call = TranscribeSegment(Projects(), executor)('owned', upload=upload, start_ms=0, end_ms=1000, model_id='model', segment_id='segment', language_tag=None, target_language_tag=None)
    if unknown:
        with pytest.raises(OSError, match='unknown provider result'):
            await call
    else:
        assert await call == 'candidate'
    assert len(executor.calls) == 1 and upload.content == b''
