CREATE TABLE IF NOT EXISTS account (
    slug text PRIMARY KEY,
    name text NOT NULL
);

CREATE TABLE IF NOT EXISTS meter (
    code text PRIMARY KEY,
    name_en text NOT NULL,
    name_tr text NOT NULL,
    unit_en text NOT NULL,
    unit_tr text NOT NULL,
    price_cents integer NOT NULL CHECK (price_cents > 0)
);

CREATE TABLE IF NOT EXISTS usage_event (
    account text REFERENCES account(slug),
    event_id uuid,
    meter text NOT NULL REFERENCES meter(code),
    quantity integer NOT NULL CHECK (quantity BETWEEN 1 AND 1000000),
    occurred_at timestamptz NOT NULL,
    received_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    bucket timestamptz GENERATED ALWAYS AS (date_trunc('hour', occurred_at, 'UTC')) STORED,
    PRIMARY KEY (account, event_id)
);

CREATE INDEX IF NOT EXISTS event_bucket_idx ON usage_event (account, bucket, meter);
CREATE INDEX IF NOT EXISTS event_recent_idx ON usage_event (account, received_at DESC, event_id);

CREATE TABLE IF NOT EXISTS dirty_hour (
    account text REFERENCES account(slug),
    bucket timestamptz,
    queued_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (account, bucket)
);
CREATE INDEX IF NOT EXISTS dirty_queue_idx ON dirty_hour (queued_at, account, bucket);

CREATE TABLE IF NOT EXISTS hourly_usage (
    account text REFERENCES account(slug),
    bucket timestamptz,
    meter text REFERENCES meter(code),
    quantity bigint NOT NULL CHECK (quantity > 0),
    event_count bigint NOT NULL CHECK (event_count > 0),
    PRIMARY KEY (account, bucket, meter)
);

CREATE OR REPLACE FUNCTION enqueue_usage_hour() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO dirty_hour (account, bucket) VALUES (NEW.account, NEW.bucket)
    ON CONFLICT (account, bucket) DO UPDATE SET queued_at = LEAST(dirty_hour.queued_at, EXCLUDED.queued_at);
    RETURN NEW;
END;
$$;

CREATE OR REPLACE TRIGGER enqueue_on_event
AFTER INSERT ON usage_event FOR EACH ROW EXECUTE FUNCTION enqueue_usage_hour();

CREATE OR REPLACE FUNCTION immutable_demo_record() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION '% are append-only', TG_TABLE_NAME USING ERRCODE = '55000';
END;
$$;

CREATE OR REPLACE TRIGGER immutable_usage_events
BEFORE UPDATE OR DELETE OR TRUNCATE ON usage_event FOR EACH STATEMENT EXECUTE FUNCTION immutable_demo_record();

CREATE OR REPLACE TRIGGER immutable_demo_rates
BEFORE UPDATE OR DELETE OR TRUNCATE ON meter FOR EACH STATEMENT EXECUTE FUNCTION immutable_demo_record();
