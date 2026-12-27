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

# Distroless runtime: static binary only, no shell or package manager.
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/randamu /usr/local/bin/randamu

EXPOSE 8080

ENTRYPOINT ["/usr/local/bin/randamu"]
