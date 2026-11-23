"""Owned dispatch receipts prevent automatic replay after uncertain Core submission."""

import json
import sqlite3
from contextlib import contextmanager

from fpl_annotation.runtime.database.migrations import Migration, apply, check

MIGRATIONS = (
    Migration(
        "core-dispatch-v1",
        """CREATE TABLE dispatch (id TEXT PRIMARY KEY, owner TEXT NOT NULL, fingerprint TEXT NOT NULL, status TEXT NOT NULL, task_id TEXT, result TEXT);""",
    ),
)

MIGRATIONS += (
    Migration(
        "core-integration-intents-v2",
        "CREATE TABLE integration_intent (id TEXT PRIMARY KEY,owner TEXT NOT NULL,actor TEXT NOT NULL);",
    ),
)


def initialize(path):
    apply(path, "core-dispatch", MIGRATIONS)


class DispatchStore:
    def __init__(self, path):
        self.path = path

    @contextmanager
    def db(self):
        check(self.path, "core-dispatch", MIGRATIONS)
        with sqlite3.connect(self.path, timeout=5) as db:
            db.row_factory = sqlite3.Row
            yield db

    def get(self, identity, owner):
        with self.db() as db:
            row = db.execute(
                "SELECT * FROM dispatch WHERE id=? AND owner=?", (identity, owner)
            ).fetchone()
        return dict(row) if row else None

    def claim(self, identity, owner, fingerprint):
        with self.db() as db:
            db.execute("BEGIN IMMEDIATE")
            row = db.execute("SELECT * FROM dispatch WHERE id=?", (identity,)).fetchone()
            if row:
                if row["owner"] != owner or row["fingerprint"] != fingerprint:
                    raise ValueError("dispatch scope conflict")
                return False
            db.execute(
                "INSERT INTO dispatch VALUES(?,?,?,?,NULL,NULL)",
                (identity, owner, fingerprint, "sending"),
            )
        return True

    def bind(self, identity, owner, task):
        with self.db() as db:
            db.execute(
                "UPDATE dispatch SET status=?,task_id=? WHERE id=? AND owner=?",
                ("bound", task, identity, owner),
            )

    def complete(self, identity, owner, result):
        with self.db() as db:
            db.execute(
                "UPDATE dispatch SET status=?,result=? WHERE id=? AND owner=?",
                ("completed", json.dumps(result), identity, owner),
            )
