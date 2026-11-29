"""enforce the per-household template name and per-date scheduled instance unique indexes (#987)

Both indexes were declared at module level without a table, so neither ``create_all`` nor 0001 ever
built them. Existing rows may therefore already break them; the upgrade resolves those duplicates
without losing completion history before it creates the indexes.

Revision ID: 0003
Revises: 0002
Create Date: 2026-11-29 12:00:00.000000

"""

from collections.abc import Sequence

import sqlalchemy as sa
from alembic import op

# Revision identifiers, used by Alembic.
revision: str = "0003"
down_revision: str | None = "0002"
branch_labels: str | Sequence[str] | None = None
depends_on: str | Sequence[str] | None = None


TEMPLATE_INDEX = "uq_chore_template_name_per_home"
INSTANCE_INDEX = "uq_chore_instance_template_per_date"
# Same predicate as models.SCHEDULED_ONLY; duplicated so the migration does not import app code.
SCHEDULED_ONLY = "is_one_off = false"
NAME_MAX_LENGTH = 150
SUFFIX_ID_LENGTH = 8

# Scheduled instances that share a template and date, best keeper first: a completed one, then the oldest.
DUPLICATE_INSTANCES_SQL = """
SELECT i.id, i.template_id, i.due_date, i.status,
       EXISTS (SELECT 1 FROM chore_completion_history h WHERE h.instance_id = i.id) AS has_history
FROM chore_instances i
WHERE i.is_one_off = false AND EXISTS (
    SELECT 1 FROM chore_instances o
    WHERE o.is_one_off = false AND o.id <> i.id
      AND o.template_id = i.template_id AND o.due_date = i.due_date
)
ORDER BY i.template_id, i.due_date, CASE WHEN i.status = 'completed' THEN 0 ELSE 1 END, i.created_at, i.id
"""

# Templates that share a name within a household, oldest first (the oldest keeps its name).
DUPLICATE_TEMPLATES_SQL = """
SELECT t.id, t.home_id, t.name
FROM chore_templates t
WHERE EXISTS (
    SELECT 1 FROM chore_templates o WHERE o.id <> t.id AND o.home_id = t.home_id AND o.name = t.name
)
ORDER BY t.home_id, t.name, t.created_at, t.id
"""


def _resolve_duplicate_instances(connection: sa.Connection) -> None:
    """Keep one scheduled instance per template and date.

    Pending duplicates without history are deleted. Duplicates that carry a completion or history
    rows become one-off instances, which the index does not cover, so no points are lost.
    """
    seen: set[tuple[object, object]] = set()
    for row in connection.execute(sa.text(DUPLICATE_INSTANCES_SQL)).mappings():
        key = (row["template_id"], row["due_date"])
        if key not in seen:
            seen.add(key)
            continue
        if row["status"] == "completed" or row["has_history"]:
            statement = "UPDATE chore_instances SET is_one_off = true WHERE id = :id"
        else:
            statement = "DELETE FROM chore_instances WHERE id = :id"
        connection.execute(sa.text(statement), {"id": row["id"]})


def _resolve_duplicate_templates(connection: sa.Connection) -> None:
    """Rename every duplicate template name but the oldest to ``<name> (<id prefix>)``."""
    seen: set[tuple[object, str]] = set()
    for row in connection.execute(sa.text(DUPLICATE_TEMPLATES_SQL)).mappings():
        key = (row["home_id"], row["name"])
        if key not in seen:
            seen.add(key)
            continue
        suffix = f" ({str(row['id']).replace('-', '')[:SUFFIX_ID_LENGTH]})"
        name = row["name"][: NAME_MAX_LENGTH - len(suffix)] + suffix
        connection.execute(
            sa.text("UPDATE chore_templates SET name = :name WHERE id = :id"), {"name": name, "id": row["id"]}
        )


def _index_names(table: str) -> set[str]:
    return {index["name"] for index in sa.inspect(op.get_bind()).get_indexes(table) if index["name"]}


def upgrade() -> None:
    """Resolve existing duplicates, then create both unique indexes unless an earlier create_all built them."""
    connection = op.get_bind()
    if TEMPLATE_INDEX not in _index_names("chore_templates"):
        _resolve_duplicate_templates(connection)
        op.create_index(TEMPLATE_INDEX, "chore_templates", ["home_id", "name"], unique=True)
    if INSTANCE_INDEX not in _index_names("chore_instances"):
        _resolve_duplicate_instances(connection)
        op.create_index(
            INSTANCE_INDEX,
            "chore_instances",
            ["template_id", "due_date"],
            unique=True,
            postgresql_where=sa.text(SCHEDULED_ONLY),
            sqlite_where=sa.text(SCHEDULED_ONLY),
        )


def downgrade() -> None:
    """Drop both unique indexes; resolved duplicates stay resolved."""
    op.drop_index(INSTANCE_INDEX, table_name="chore_instances")
    op.drop_index(TEMPLATE_INDEX, table_name="chore_templates")
