# syntax=docker/dockerfile:1
# Optional operator image containing python3 and the required cloud CLIs.
ARG AGENTUSE_BASE=python:3.12-slim-bookworm
FROM --platform=$BUILDPLATFORM node:22-bookworm-slim AS web
WORKDIR /src
COPY client/frontend/package*.json client/frontend/
COPY server/frontend/package*.json server/frontend/
RUN --mount=type=cache,target=/root/.npm \
    npm ci --prefix client/frontend && npm ci --prefix server/frontend
COPY client/frontend/ client/frontend/
COPY server/frontend/ server/frontend/
COPY assets/brand/ assets/brand/
COPY docs/ docs/
COPY harnessctl/harness/ harnessctl/harness/
COPY internal/workspace/item_icons.txt internal/workspace/item_icons.txt
RUN npm run build --prefix client/frontend && npm run build --prefix server/frontend

FROM --platform=$BUILDPLATFORM golang:1.25-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
COPY --from=web /src/client/frontend/dist client/frontend/dist
COPY --from=web /src/server/frontend/dist server/frontend/dist
ARG VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    make -o web dist "VERSION=$VERSION"

FROM --platform=$BUILDPLATFORM debian:bookworm-slim AS fonts
RUN apt-get update && apt-get install -y --no-install-recommends fonts-noto-cjk

FROM ${AGENTUSE_BASE}
ARG TARGETARCH
COPY --from=fonts /usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc /usr/share/fonts/opentype/noto/
COPY --from=fonts /usr/share/doc/fonts-noto-cjk/copyright /usr/share/doc/fonts-noto-cjk/copyright
LABEL org.opencontainers.image.source=https://github.com/memory-co/agentuse
ENV HOME=/data TMPDIR=/data AGENTUSE_DIST=/opt/agentuse/dist AGENTUSE_CONTAINER=1 PATH="/opt/harness/bin:${PATH}"
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build --chmod=0755 /src/dist/ /opt/agentuse/dist/
RUN ln /opt/agentuse/dist/agentuse-linux-${TARGETARCH} /usr/local/bin/agentuse && \
    ln /opt/agentuse/dist/agentuse-proxy-linux-${TARGETARCH} /usr/local/bin/agentuse-proxy && \
    mkdir -p /data/.agentuse && chmod 700 /data/.agentuse && chown -R 65532:65532 /data
WORKDIR /data
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/agentuse"]
CMD ["start"]
