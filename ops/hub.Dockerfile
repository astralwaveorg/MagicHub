FROM node:22-bookworm-slim@sha256:be979e5523c76fa4d5ca4ebd3099078f220aa47ec39c48ad5b5df9314debd6eb AS web
WORKDIR /src/apps/web
COPY apps/web/package*.json ./
RUN npm ci --no-audit --no-fund
COPY apps/web/ ./
RUN npm run build

FROM golang:1.25-bookworm@sha256:3b4a11519ad929d1e1d261a12cff056f0c85b735253d7d861346b9c6f8b36437 AS hub
ARG REVISION
WORKDIR /src
COPY services/hub/go.mod services/hub/go.sum ./
RUN go mod download
COPY services/hub/ ./
RUN test -n "$REVISION" && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.buildRevision=$REVISION" -o /hub .

FROM debian:bookworm-slim@sha256:e67eeead736ff7bbe258ef088bff683635c561b1fcfefad0806c1df4ab49ce0e AS engine
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl && rm -rf /var/lib/apt/lists/*
RUN set -eu; case "$(dpkg --print-architecture)" in \
      amd64) file=mihomo-linux-amd64-v1-v1.19.34.gz; sha=0c07340a01408d033dda4088ea2a4c1e4d82aeed7b2f84f7c046e93b6ff3290c ;; \
      arm64) file=mihomo-linux-arm64-v1.19.34.gz; sha=daaf78a6240a282cdfd75bcbf98fe321f6bd52765cc29e79f344191198f0b50f ;; \
      *) exit 1 ;; esac; \
    curl --proto '=https' -fsSL --retry 3 "https://github.com/MetaCubeX/mihomo/releases/download/v1.19.34/$file" -o /tmp/mihomo.gz; \
    echo "$sha  /tmp/mihomo.gz" | sha256sum -c -; gzip -dc /tmp/mihomo.gz >/mihomo; chmod 0755 /mihomo

FROM debian:bookworm-slim@sha256:e67eeead736ff7bbe258ef088bff683635c561b1fcfefad0806c1df4ab49ce0e
ARG REVISION
LABEL org.opencontainers.image.source="https://github.com/astralwaveorg/MagicHub" org.opencontainers.image.revision="$REVISION"
COPY --from=hub /hub /usr/local/bin/hub
COPY --from=web /src/apps/web/dist /web
COPY --from=engine /mihomo /usr/local/bin/mihomo
COPY --from=engine /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
RUN mkdir -p /data /backup && chown 10001:10001 /data /backup
ENV HUB_DATA=/data HUB_WEB=/web HUB_LISTEN=0.0.0.0:8080 HUB_OMNISUB=http://omnisub:25500
EXPOSE 8080
USER 10001:10001
ENTRYPOINT ["/usr/local/bin/hub"]
