FROM ruby:3.4.13-slim-bookworm AS base
WORKDIR /app
RUN apt-get update && apt-get install -y --no-install-recommends build-essential libpq-dev \
    && rm -rf /var/lib/apt/lists/*
COPY Gemfile Gemfile.lock ./
ENV BUNDLE_FROZEN=true

FROM base AS verify
RUN bundle install
COPY . .
USER 10001:10001
CMD ["bundle", "exec", "ruby", "test/dashboard_test.rb"]

FROM base AS gems
ENV BUNDLE_WITHOUT=test
RUN bundle install

FROM ruby:3.4.13-slim-bookworm AS runtime
RUN apt-get update && apt-get install -y --no-install-recommends libpq5 \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /app
ENV BUNDLE_FROZEN=true BUNDLE_WITHOUT=test RACK_ENV=production
COPY --from=gems /usr/local/bundle /usr/local/bundle
COPY . .
USER 10001:10001
EXPOSE 4567
CMD ["bundle", "exec", "puma", "--bind", "tcp://0.0.0.0:4567", "config.ru"]
