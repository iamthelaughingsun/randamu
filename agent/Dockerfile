FROM python:3.12-slim

ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 \
    HOME=/data/agent/home \
    AGENT_DATA_DIR=/data/agent \
    SANDBOX_URL=http://sandbox:8000

RUN useradd --create-home --uid 10002 agent && mkdir -p /data/agent/home /data/agent/users \
    && chown -R agent:agent /data/agent

COPY requirements.txt /app/requirements.txt
RUN pip install --no-cache-dir -r /app/requirements.txt

COPY app.py /app/app.py

USER agent
WORKDIR /app
EXPOSE 8000
CMD ["uvicorn", "app:app", "--host", "0.0.0.0", "--port", "8000"]
