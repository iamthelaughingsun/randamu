# syntax=docker/dockerfile:1

FROM golang:1.26-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/randomu ./cmd/randomu

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S randomu \
    && adduser -S -G randomu randomu

COPY --from=build /out/randomu /usr/local/bin/randomu

USER randomu
EXPOSE 8080

ENTRYPOINT ["/usr/local/bin/randomu"]
