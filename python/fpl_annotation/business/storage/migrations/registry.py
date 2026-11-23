"""Versioned schema for the Annotation owner."""

from fpl_annotation.business.storage.migrations.versions.v0001 import SQL
from fpl_annotation.business.storage.migrations.versions.v0002 import SQL as RECEIPTS
from fpl_annotation.runtime.database.migrations import Migration

MIGRATIONS = (Migration("0001_annotation", SQL), Migration("0002_import_receipts", RECEIPTS))
