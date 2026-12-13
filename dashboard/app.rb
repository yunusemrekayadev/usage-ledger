require 'json'
require 'rack/utils'
require 'sinatra/base'
require 'time'
require_relative 'report'
require_relative 'translations'

class Dashboard < Sinatra::Base
  set :server, :puma
  set :store, ReportStore.new
  set :host_authorization, { permitted_hosts: ['dashboard', 'localhost', '127.0.0.1', 'example.org'] }
  set :show_exceptions, false
  set :absolute_redirects, false

  helpers do
    def escape(value)
      Rack::Utils.escape_html(value.to_s)
    end

    def t(key)
      @copy.fetch(key)
    end

    def number(value)
      value.to_i.to_s.reverse.scan(/.{1,3}/).join(@lang == 'tr' ? '.' : ',').reverse
    end

    def money(cents)
      whole, fraction = cents.to_i.divmod(100)
      if @lang == 'tr'
        "#{number(whole)},#{format('%02d', fraction)} $"
      else
        "$#{number(whole)}.#{format('%02d', fraction)}"
      end
    end

    def meter_name(row)
      row.fetch("name_#{@lang}")
    end

    def timestamp(value)
      Time.parse(value).utc.strftime(@lang == 'tr' ? '%d.%m.%Y %H:%M' : '%Y-%m-%d %H:%M')
    end

    def cells
      lookup = @report.trend.to_h { |row| [Date.iso8601(row.fetch('day')), row.fetch('cents').to_i] }
      last_day = lookup.keys.max || @report.period.start
      first_day = [@report.period.start, last_day - 13].max
      (first_day..last_day).map { |day| [day, lookup.fetch(day, 0)] }
    end
  end

  before do
    @lang = params['lang'] == 'tr' ? 'tr' : 'en'
    @copy = TRANSLATIONS.fetch(@lang)
  end

  get '/health' do
    halt 503, 'unavailable' unless settings.store.healthy?
    'ok'
  end

  get '/' do
    if params.key?('year') || params.key?('month')
      selected = Period.new("#{params['year']}-#{params['month']}")
      redirect "/?#{Rack::Utils.build_query(lang: @lang, account: params['account'].to_s, period: selected.key)}", 303
    end
    @report = settings.store.fetch(params['account'], Period.new(params['period']))
    erb :index
  end

  error PG::Error do
    status 503
    erb :unavailable
  end
end
