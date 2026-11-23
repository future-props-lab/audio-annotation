import asyncio
import pytest
from fpl_annotation.business.storage.document_edits import SqlDocumentEdits

async def test_sql_adapter_rolls_back_cancelled_document_write():

    class Session:
        rolled_back = False

        async def rollback(self):
            self.rolled_back = True

    class Projects:

        async def put_document(self, *_args, **_kwargs):
            raise asyncio.CancelledError
    session = Session()
    store = SqlDocumentEdits(session, 'owner', Projects())
    with pytest.raises(asyncio.CancelledError):
        await store.commit('project', None, None)
    assert session.rolled_back
