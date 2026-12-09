ARG GO_VERSION=1.27
FROM golang:${GO_VERSION}-alpine AS build

ARG VERSION=3.1.0
ARG BUILD_TIME=unknown

WORKDIR /src
ENV CGO_ENABLED=0
ENV GOFLAGS=-trimpath
ENV GOPROXY=https://goproxy.cn,direct

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN go build -trimpath -ldflags "-s -w -X main.version=${VERSION} -X main.buildTime=${BUILD_TIME}" -o /out/anqiong ./cmd/anqiong

ARG FFUF_VERSION=v2.1.0
ARG NUCLEI_VERSION=v3.3.7
FROM golang:${GO_VERSION}-alpine AS tools
ARG FFUF_VERSION=v2.1.0
ARG NUCLEI_VERSION=v3.3.7
ENV GOPROXY=https://goproxy.cn,direct
RUN apk add --no-cache git \
    && GOBIN=/out go install github.com/ffuf/ffuf/v2@${FFUF_VERSION} \
    && GOBIN=/out go install github.com/projectdiscovery/nuclei/v3/cmd/nuclei@${NUCLEI_VERSION}

FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata openvpn iproute2 \
        curl wget jq nmap nmap-scripts python3 py3-pip bind-tools netcat-openbsd \
        git tar unzip \
    && pip install --no-cache-dir --break-system-packages pwntools sqlmap \
    && addgroup -S anqiong \
    && adduser -S -G anqiong anqiong

COPY --from=tools /out/ffuf /usr/local/bin/ffuf
COPY --from=tools /out/nuclei /usr/local/bin/nuclei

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
