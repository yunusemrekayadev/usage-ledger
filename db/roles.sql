\getenv ledger_writer_password LEDGER_WRITER_PASSWORD
\getenv ledger_worker_password LEDGER_WORKER_PASSWORD
\getenv ledger_reader_password LEDGER_READER_PASSWORD

SELECT format('CREATE ROLE %I LOGIN', role_name)
FROM (VALUES ('ledger_writer'), ('ledger_worker'), ('ledger_reader')) AS roles(role_name)
WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = role_name)
\gexec

ALTER ROLE ledger_writer PASSWORD :'ledger_writer_password';
ALTER ROLE ledger_worker PASSWORD :'ledger_worker_password';
ALTER ROLE ledger_reader PASSWORD :'ledger_reader_password';
GRANT CONNECT ON DATABASE usage_ledger TO ledger_writer, ledger_worker, ledger_reader;
GRANT USAGE ON SCHEMA public TO ledger_writer, ledger_worker, ledger_reader;

GRANT SELECT ON account, meter, usage_event TO ledger_writer;
GRANT INSERT ON usage_event TO ledger_writer;
GRANT SELECT, INSERT, UPDATE ON dirty_hour TO ledger_writer;

GRANT SELECT ON usage_event TO ledger_worker;
GRANT SELECT, DELETE, UPDATE ON dirty_hour TO ledger_worker;
GRANT SELECT, INSERT, UPDATE, DELETE ON hourly_usage TO ledger_worker;

GRANT SELECT ON account, meter, usage_event, dirty_hour, hourly_usage TO ledger_reader;
