FROM python:3.14-slim-bookworm AS base
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 PIP_DISABLE_PIP_VERSION_CHECK=1
WORKDIR /app
COPY requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt
COPY ledger_worker.py .

FROM base AS verify
ENV COVERAGE_FILE=/tmp/.coverage
COPY requirements-test.txt .
RUN pip install --no-cache-dir -r requirements-test.txt
COPY tests ./tests
USER 10001:10001
CMD ["python", "-m", "pytest", "-q", "--cov=ledger_worker", "--cov-report=term-missing", "-o", "cache_dir=/tmp/usage-ledger-pytest"]

FROM base AS runtime
USER 10001:10001
CMD ["python", "ledger_worker.py"]
