ENV['RACK_ENV'] = 'test'

require 'minitest/autorun'
require 'rack/test'
require_relative '../app'

class DashboardTest < Minitest::Test
  include Rack::Test::Methods

  def app
    Dashboard
  end

  def test_half_open_utc_billing_period
    period = Period.new('2028-02')
    assert_equal Date.new(2028, 2, 1), period.start
    assert_equal Date.new(2028, 3, 1), period.finish
    assert_equal '2026-12', Period.new('2028-13').key
    assert_equal '2026-12', Period.new(['2028-02']).key
  end

  def test_invoice_uses_integer_cents
    report = Report.new(accounts: [], account: {}, period: Period.new(nil),
                        meters: [{ 'quantity' => '250', 'price_cents' => '2', 'event_count' => '3' },
                                 { 'quantity' => '37', 'price_cents' => '12', 'event_count' => '2' }],
                        activity: [], trend: [], pending: 0, hours: 1)
    assert_equal 944, report.total_cents
    assert_equal 5, report.event_count
  end

  def test_bilingual_render_and_account_filter_against_postgresql
    skip 'use the Docker Compose verification service' unless ENV['LEDGER_INTEGRATION'] == '1'

    get '/health'
    assert last_response.ok?
    get '/', account: 'harbor', period: '2026-12', lang: 'tr'
    assert last_response.ok?, last_response.body
    assert_includes last_response.body, 'Kullanım ve faturalama'
    assert_includes last_response.body, 'Harbor Labs'
    assert_includes last_response.body, 'data-account="harbor"'
    assert_includes last_response.body, 'API istekleri'
    get '/', account: 'northstar', period: '2020-01'
    assert last_response.ok?, last_response.body
    assert_includes last_response.body, 'data-total="0"'
    assert_includes last_response.body, 'No events for this period.'
  end
end
