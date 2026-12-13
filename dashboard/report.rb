require 'date'
require 'pg'

class Period
  DEFAULT = '2026-12'
  FORMAT = /\A20[0-9]{2}-(0[1-9]|1[0-2])\z/

  attr_reader :key, :start, :finish

  def initialize(value)
    @key = FORMAT.match?(value.to_s) ? value : DEFAULT
    @start = Date.iso8601("#{@key}-01")
    @finish = @start.next_month
  end
end

Report = Data.define(:accounts, :account, :period, :meters, :activity, :trend, :pending, :hours) do
  def total_cents
    meters.sum { |meter| meter['quantity'].to_i * meter['price_cents'].to_i }
  end

  def event_count
    meters.sum { |meter| meter['event_count'].to_i }
  end
end

class ReportStore
  def open(&block)
    PG.connect(connect_timeout: 3, options: '-c statement_timeout=4000 -c default_transaction_read_only=on -c timezone=UTC', &block)
  end

  def healthy?
    open { |connection| connection.exec('SELECT 1 FROM meter LIMIT 1').ntuples == 1 }
  end

  def fetch(account_slug, period)
    open do |connection|
      connection.transaction do |transaction|
        transaction.exec('SET TRANSACTION ISOLATION LEVEL REPEATABLE READ READ ONLY')
        accounts = transaction.exec('SELECT slug, name FROM account ORDER BY name').to_a
        account = accounts.find { |item| item['slug'] == account_slug } ||
                  accounts.find { |item| item['slug'] == 'northstar' } || accounts.fetch(0)
        bounds = [account.fetch('slug'), period.start.iso8601, period.finish.iso8601]
        meters = transaction.exec_params(<<~SQL, bounds).to_a
          SELECT m.*, COALESCE(SUM(h.quantity), 0) AS quantity, COALESCE(SUM(h.event_count), 0) AS event_count
          FROM meter m LEFT JOIN hourly_usage h ON h.meter = m.code AND h.account = $1
            AND h.bucket >= $2::date AND h.bucket < $3::date
          GROUP BY m.code ORDER BY m.code
        SQL
        counts = transaction.exec_params(<<~SQL, bounds).first
          SELECT (SELECT count(*) FROM dirty_hour WHERE account = $1 AND bucket >= $2::date AND bucket < $3::date) AS pending,
                 (SELECT count(DISTINCT bucket) FROM hourly_usage WHERE account = $1 AND bucket >= $2::date AND bucket < $3::date) AS hours
        SQL
        activity = transaction.exec_params(<<~SQL, bounds).to_a
          SELECT e.meter, e.quantity, e.event_id, e.occurred_at, e.received_at,
                 m.name_en, m.name_tr, (e.received_at >= e.bucket + interval '1 hour') AS late
          FROM usage_event e JOIN meter m ON m.code = e.meter
          WHERE e.account = $1 AND e.bucket >= $2::date AND e.bucket < $3::date
          ORDER BY e.received_at DESC, e.event_id DESC LIMIT 6
        SQL
        trend = transaction.exec_params(<<~SQL, bounds).to_a
          SELECT (h.bucket AT TIME ZONE 'UTC')::date AS day, SUM(h.quantity::numeric * m.price_cents) AS cents
          FROM hourly_usage h JOIN meter m ON m.code = h.meter
          WHERE h.account = $1 AND h.bucket >= $2::date AND h.bucket < $3::date
          GROUP BY 1 ORDER BY 1
        SQL
        Report.new(accounts:, account:, period:, meters:, activity:, trend:,
                   pending: counts.fetch('pending').to_i, hours: counts.fetch('hours').to_i)
      end
    end
  end

  private :open
end
