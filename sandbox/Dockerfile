FROM python:3.12-slim

ENV DEBIAN_FRONTEND=noninteractive PYTHONDONTWRITEBYTECODE=1

# Toolchains for "build a program in any language" plus document tooling.
RUN apt-get update && apt-get install -y --no-install-recommends \
        bash ca-certificates curl git zip unzip \
        nodejs npm \
        gcc g++ make \
        golang-go \
        rustc cargo \
        default-jdk-headless \
        pandoc \
    && rm -rf /var/lib/apt/lists/*

COPY requirements.txt /app/requirements.txt
RUN pip install --no-cache-dir -r /app/requirements.txt

COPY server.py /app/server.py

RUN useradd --create-home --uid 10001 sandbox
USER sandbox
WORKDIR /tmp

EXPOSE 8000
CMD ["uvicorn", "server:app", "--host", "0.0.0.0", "--port", "8000", "--app-dir", "/app"]
