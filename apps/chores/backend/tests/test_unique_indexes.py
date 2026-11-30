"""The template-name and scheduled-instance unique indexes are enforced, and migration 0003 adopts dirty data (#987)."""

import uuid
from collections.abc import AsyncGenerator
from datetime import date
from unittest.mock import AsyncMock, patch

import pytest
import pytest_asyncio
from alembic import command
from backend_shared.migrations import alembic_config
from sqlalchemy import inspect, text
from sqlalchemy.engine import Connection
from sqlalchemy.exc import IntegrityError
from sqlalchemy.ext.asyncio import AsyncEngine, create_async_engine
from sqlmodel.ext.asyncio.session import AsyncSession
from src.core.database import BACKEND_DIR
from src.features.chore_management.models import ChoreInstance, ChoreTemplate
from src.features.chore_management.services import instance_service
from src.features.chore_management.services.instance_service import InstanceService

HOME = uuid.UUID("00000000-0000-0000-0000-0000000000d1")
OTHER_HOME = uuid.UUID("00000000-0000-0000-0000-0000000000d2")
DAY = date(2026, 11, 29)


async def _template(session: AsyncSession, home_id: uuid.UUID = HOME, name: str = "Dishes") -> ChoreTemplate:
    template = ChoreTemplate(home_id=home_id, name=name, points=5)
    session.add(template)
    await session.commit()
    return template


def _instance(template: ChoreTemplate, *, is_one_off: bool = False) -> ChoreInstance:
    return ChoreInstance(template_id=template.id, home_id=template.home_id, due_date=DAY, is_one_off=is_one_off)


@pytest.mark.asyncio
async def test_second_scheduled_instance_for_the_same_template_and_date_is_rejected(db_session: AsyncSession):
    template = await _template(db_session)
    db_session.add(_instance(template))
    await db_session.commit()

    db_session.add(_instance(template))
    with pytest.raises(IntegrityError):
        await db_session.commit()


@pytest.mark.asyncio
async def test_one_off_instances_may_share_the_date_of_the_scheduled_one(db_session: AsyncSession):
    template = await _template(db_session)
    db_session.add_all(
        [_instance(template), _instance(template, is_one_off=True), _instance(template, is_one_off=True)]
    )
    await db_session.commit()


@pytest.mark.asyncio
async def test_template_names_are_unique_per_household_only(db_session: AsyncSession):
    await _template(db_session)
    await _template(db_session, home_id=OTHER_HOME)

    db_session.add(ChoreTemplate(home_id=HOME, name="Dishes", points=1))
    with pytest.raises(IntegrityError):
        await db_session.commit()


@pytest.mark.asyncio
async def test_reset_that_loses_the_race_on_the_index_rolls_back_quietly(db_session: AsyncSession):
    await _template(db_session)
    duplicate = IntegrityError("INSERT INTO chore_instances", {}, Exception("duplicate key"))
    with (
        patch.object(db_session, "commit", AsyncMock(side_effect=duplicate)),
        patch.object(db_session, "rollback", AsyncMock()) as rollback,
        patch.object(instance_service.logger, "error") as error,
    ):
        await InstanceService.ensure_household_reset(db_session, HOME, DAY)

    rollback.assert_awaited()
    error.assert_not_called()


@pytest_asyncio.fixture
async def sqlite_engine() -> AsyncGenerator[AsyncEngine]:
    engine = create_async_engine("sqlite+aiosqlite:///:memory:")
    yield engine
    await engine.dispose()


def _seed_duplicates(connection: Connection) -> dict[str, str]:
    """Write rows at revision 0002 that break both indexes; return their ids by role."""
    ids = {role: uuid.uuid4().hex for role in ("t1", "t2", "keep", "completed", "pending", "history", "one_off")}
    home = HOME.hex
    for day, template in enumerate(("t1", "t2"), start=1):
        connection.execute(
            text(
                "INSERT INTO chore_templates (id, home_id, name, points, is_non_cumulative, created_at)"
                " VALUES (:id, :h, 'Dishes', 5, 1, :c)"
            ),
            {"id": ids[template], "h": home, "c": f"2026-10-0{day}"},
        )
    rows = [("keep", "pending", 0), ("completed", "completed", 0), ("pending", "pending", 0), ("history", "pending", 0)]
    rows.append(("one_off", "pending", 1))
    for offset, (role, status, one_off) in enumerate(rows):
        connection.execute(
            text(
                "INSERT INTO chore_instances (id, template_id, home_id, due_date, status, points_awarded, is_one_off,"
                " created_at) VALUES (:id, :t, :h, :d, :s, 0, :o, :c)"
            ),
            {
                "id": ids[role],
                "t": ids["t1"],
                "h": home,
                "d": DAY,
                "s": status,
                "o": one_off,
                "c": f"2026-11-0{offset + 1}",
            },
        )
    connection.execute(
        text(
            "INSERT INTO chore_completion_history (id, template_id, instance_id, home_id, completed_by, completed_at,"
            " points_awarded) VALUES (:id, :t, :i, :h, :u, :c, 5)"
        ),
        {
            "id": uuid.uuid4().hex,
            "t": ids["t1"],
            "i": ids["history"],
            "h": home,
            "u": uuid.uuid4().hex,
            "c": "2026-11-29",
        },
    )
    return ids


@pytest.mark.asyncio
async def test_migration_resolves_existing_duplicates_and_round_trips(sqlite_engine: AsyncEngine):
    def migrate(connection: Connection) -> None:
        config = alembic_config(BACKEND_DIR, connection)
        command.upgrade(config, "0002")
        ids = _seed_duplicates(connection)

        command.upgrade(config, "head")

        instances = dict(connection.execute(text("SELECT id, is_one_off FROM chore_instances")).all())
        # The completed instance is kept as the scheduled one; the history-bearing duplicate turns
        # into a one-off, the bare pending duplicates are removed.
        assert instances == {ids["completed"]: 0, ids["history"]: 1, ids["one_off"]: 1}
        names = dict(connection.execute(text("SELECT id, name FROM chore_templates")).all())
        assert names[ids["t1"]] == "Dishes"
        assert names[ids["t2"]] == f"Dishes ({ids['t2'][:8]})"
        _assert_indexes(connection, present=True)

        command.downgrade(config, "0002")
        _assert_indexes(connection, present=False)
        command.upgrade(config, "head")
        _assert_indexes(connection, present=True)

    async with sqlite_engine.connect() as connection:
        await connection.run_sync(migrate)


def _assert_indexes(connection: Connection, *, present: bool) -> None:
    inspector = inspect(connection)
    names = {i["name"] for table in ("chore_templates", "chore_instances") for i in inspector.get_indexes(table)}
    expected = {"uq_chore_template_name_per_home", "uq_chore_instance_template_per_date"}
    assert (expected <= names) is present
