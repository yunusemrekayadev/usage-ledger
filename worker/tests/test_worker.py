import os
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from uuid import uuid4

import psycopg
import pytest
from psycopg import sql

import ledger_worker


def test_integer_totals_count_events_and_group_by_meter():
    assert ledger_worker.aggregate([("storage", 8), ("api", 6), ("storage", 2)]) == {
        "api": (6, 1),
        "storage": (10, 2),
    }
    assert ledger_worker.aggregate([]) == {}


@pytest.fixture
def database():
    if os.environ.get("LEDGER_INTEGRATION") != "1":
        pytest.skip("use the Docker Compose verification service")

    schema = sql.Identifier(f"test_{uuid4().hex}")
    with psycopg.connect(
        user="ledger_admin", password=os.environ["LEDGER_ADMIN_PASSWORD"], autocommit=True,
    ) as owner:
        owner.execute(sql.SQL("CREATE SCHEMA {}").format(schema))
        try:
            owner.execute(sql.SQL("SET search_path TO {}").format(schema))
            owner.execute(Path("/fixtures/schema.sql").read_text(encoding="utf-8"))
            owner.execute(sql.SQL("GRANT USAGE ON SCHEMA {} TO ledger_worker").format(schema))
            owner.execute("GRANT SELECT ON usage_event TO ledger_worker")
            owner.execute("GRANT SELECT, UPDATE, DELETE ON dirty_hour TO ledger_worker")
            owner.execute("GRANT SELECT, INSERT, UPDATE, DELETE ON hourly_usage TO ledger_worker")
            owner.execute("INSERT INTO account VALUES ('demo', 'Demo')")
            owner.execute("INSERT INTO meter VALUES ('api', 'API', 'API', 'requests', 'istek', 2)")
            with psycopg.connect(autocommit=True) as worker:
                worker.execute(sql.SQL("SET search_path TO {}").format(schema))
                yield owner, worker, schema
        finally:
            owner.execute(sql.SQL("DROP SCHEMA {} CASCADE").format(schema))


def insert(connection, quantity):
    connection.execute(
        """INSERT INTO usage_event (account, event_id, meter, quantity, occurred_at)
           VALUES ('demo', %s, 'api', %s, '2026-11-30T23:59:59.999999Z')""",
        (uuid4(), quantity),
    )


def total(connection):
    return connection.execute(
        "SELECT quantity, event_count, bucket AT TIME ZONE 'UTC' FROM hourly_usage",
    ).fetchall()


def test_late_event_replaces_the_original_hour_and_replay_does_not_add(database):
    owner, worker, _ = database
    insert(owner, 10)
    assert ledger_worker.process_hour(worker)
    assert total(owner)[0][:2] == (10, 1)
    assert total(owner)[0][2].isoformat() == "2026-11-30T23:00:00"

    insert(owner, 7)
    assert ledger_worker.process_hour(worker)
    assert total(owner)[0][:2] == (17, 2)
    owner.execute("INSERT INTO dirty_hour (account, bucket) SELECT account, bucket FROM hourly_usage")
    assert ledger_worker.process_hour(worker)
    assert total(owner)[0][:2] == (17, 2)
    assert not ledger_worker.process_hour(worker)


def test_failures_roll_back_projection_and_keep_queue_row(database, monkeypatch):
    owner, worker, _ = database
    insert(owner, 6)
    assert ledger_worker.process_hour(worker)
    insert(owner, 12)
    with monkeypatch.context() as restore:
        restore.setattr(ledger_worker, "CLEAR_QUEUE", "DELETE FROM missing_queue WHERE account = %s AND bucket = %s")
        with pytest.raises(psycopg.errors.UndefinedTable):
            ledger_worker.process_hour(worker)
    assert total(owner)[0][:2] == (6, 1)
    assert owner.execute("SELECT count(*) FROM dirty_hour").fetchone()[0] == 1
    assert ledger_worker.process_hour(worker)
    assert total(owner)[0][:2] == (18, 2)


def test_writer_waiting_on_queue_lock_cannot_lose_late_event(database):
    owner, worker, schema = database
    insert(owner, 10)

    def concurrent_insert():
        with psycopg.connect(
            user="ledger_admin", password=os.environ["LEDGER_ADMIN_PASSWORD"],
            autocommit=True, application_name="usage_ledger_concurrency_test",
            options="-c statement_timeout=5000",
        ) as writer:
            writer.execute(sql.SQL("SET search_path TO {}").format(schema))
            insert(writer, 9)

    with ThreadPoolExecutor(max_workers=1) as pool:
        with worker.transaction():
            worker.execute(ledger_worker.CLAIM).fetchone()
            future = pool.submit(concurrent_insert)
            deadline = time.monotonic() + 3
            while time.monotonic() < deadline:
                blocked = owner.execute(
                    """SELECT EXISTS (SELECT 1 FROM pg_stat_activity
                       WHERE application_name = 'usage_ledger_concurrency_test'
                       AND cardinality(pg_blocking_pids(pid)) > 0)""",
                ).fetchone()[0]
                if blocked:
                    break
                time.sleep(0.02)
            else:
                pytest.fail("writer never waited on the claimed hour")
            assert ledger_worker.process_hour(worker)
            assert total(worker)[0][:2] == (10, 1)
        future.result(timeout=3)

    assert ledger_worker.process_hour(worker)
    assert total(owner)[0][:2] == (19, 2)
    assert not ledger_worker.process_hour(worker)


def test_ledger_and_prices_cannot_be_modified(database):
    owner, _, _ = database
    insert(owner, 2)
    for command in (
        "DELETE FROM usage_event",
        "UPDATE usage_event SET quantity = 5",
        "TRUNCATE usage_event",
        "UPDATE meter SET price_cents = 10",
    ):
        with pytest.raises(psycopg.errors.ObjectNotInPrerequisiteState):
            owner.execute(command)
