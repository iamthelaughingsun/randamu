# syntax=docker/dockerfile:1

FROM golang:1.26-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY agent/ ./agent/
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/agent ./agent \
    && mkdir -p /out/data/home /out/data/users \
    && chown -R 10002:10002 /out/data

# Distroless runtime: static Go binary, no shell. Keep uid 10002 so existing
# agentdata volumes created by the former Python image stay writable.
FROM gcr.io/distroless/static-debian12

ENV HOME=/data/agent/home \
    AGENT_DATA_DIR=/data/agent \
    SANDBOX_URL=http://sandbox:8000

COPY --from=build /out/agent /agent
COPY --from=build --chown=10002:10002 /out/data /data/agent

USER 10002:10002
EXPOSE 8000

ENTRYPOINT ["/agent"]
