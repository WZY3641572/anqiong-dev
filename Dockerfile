ARG GO_VERSION=1.27
FROM golang:${GO_VERSION}-alpine AS build

ARG VERSION=3.0.0
ARG BUILD_TIME=unknown

WORKDIR /src
ENV CGO_ENABLED=0
ENV GOFLAGS=-trimpath
ENV GOPROXY=https://goproxy.cn,direct

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN go build -trimpath -ldflags "-s -w -X main.version=${VERSION} -X main.buildTime=${BUILD_TIME}" -o /out/anqiong ./cmd/anqiong

FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata openvpn iproute2 \
    && addgroup -S anqiong \
    && adduser -S -G anqiong anqiong

WORKDIR /app
COPY --from=build /out/anqiong /app/anqiong
RUN mkdir -p /app/data && chown -R anqiong:anqiong /app

USER anqiong
ENV ANQIONG_BIND=0.0.0.0:8787
ENV ANQIONG_DATA_DIR=/app/data

EXPOSE 8787
VOLUME ["/app/data"]

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8787/api/health >/dev/null || exit 1

ENTRYPOINT ["/app/anqiong"]
