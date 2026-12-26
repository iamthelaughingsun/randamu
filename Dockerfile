# syntax=docker/dockerfile:1

# Build the React chat and static Nuxt console into the embedded filesystem.
FROM node:24-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
COPY web/dashboard/package.json web/dashboard/package-lock.json ./dashboard/
RUN npm ci && npm ci --prefix dashboard
COPY web/ ./
RUN npm run build

FROM golang:1.26-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=web /internal/webui/dist ./internal/webui/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/randamu ./cmd/randamu

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S randamu \
    && adduser -S -G randamu randamu

COPY --from=build /out/randamu /usr/local/bin/randamu

USER randamu
EXPOSE 8080

ENTRYPOINT ["/usr/local/bin/randamu"]
