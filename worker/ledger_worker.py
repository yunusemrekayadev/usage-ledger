"""Build replaceable UTC-hour projections from the append-only usage ledger."""

import logging
import signal
from collections import defaultdict
from threading import Event

import psycopg

logger = logging.getLogger(__name__)

CLAIM = """
    SELECT account, bucket FROM dirty_hour
    ORDER BY queued_at, account, bucket
    LIMIT 1 FOR UPDATE SKIP LOCKED
"""

READ_EVENTS = """
    SELECT meter, quantity FROM usage_event
    WHERE account = %s AND bucket = %s
"""

REPLACE_HOUR = """
    INSERT INTO hourly_usage (account, bucket, meter, quantity, event_count)
    VALUES (%s, %s, %s, %s, %s)
"""

CLEAR_QUEUE = "DELETE FROM dirty_hour WHERE account = %s AND bucket = %s"
CLEAR_HOUR = "DELETE FROM hourly_usage WHERE account = %s AND bucket = %s"


def aggregate(entries):
    totals = defaultdict(lambda: (0, 0))
    for meter, quantity in entries:
        previous_quantity, count = totals[meter]
        totals[meter] = (previous_quantity + quantity, count + 1)
    return dict(sorted(totals.items()))


def process_hour(connection):
    """Commit a complete replacement and acknowledge the queue row together."""
    with connection.transaction(), connection.cursor() as cursor:
        job = cursor.execute(CLAIM).fetchone()
        if job is None:
            return False

        # READ COMMITTED takes a fresh snapshot after acquiring the queue lock.
        # A writer waiting on that lock inserts a fresh queue row on commit.
        with connection.cursor(name="hour_events") as entries:
            totals = aggregate(entries.execute(READ_EVENTS, job))
        cursor.execute(CLEAR_HOUR, job)
        cursor.executemany(
            REPLACE_HOUR,
            [(*job, meter, quantity, count) for meter, (quantity, count) in totals.items()],
        )
        cursor.execute(CLEAR_QUEUE, job)
    return True


def run(stop):
    while not stop.is_set():
        try:
            with psycopg.connect(
                autocommit=True, connect_timeout=4, options="-c statement_timeout=5000",
            ) as connection:
                while not stop.is_set():
                    if not process_hour(connection):
                        stop.wait(0.3)
        except psycopg.Error as error:
            logger.warning("Aggregation will retry (%s)", type(error).__name__)
            stop.wait(1.5)


def main():
    logging.basicConfig(level=logging.INFO)
    stop = Event()
    for name in (signal.SIGINT, signal.SIGTERM):
        signal.signal(name, lambda _signal, _frame: stop.set())
    run(stop)


if __name__ == "__main__":
    main()
