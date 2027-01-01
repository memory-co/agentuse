# Build with dist/ as the context. Both architectures come from the same
# distribution as the Server's /download endpoint.
FROM python:3.12-slim-bookworm
ARG TARGETARCH
LABEL org.opencontainers.image.source=https://github.com/memory-co/agentuse
ENV HOME=/data PATH="/opt/harness/bin:${PATH}"
COPY agentuse-linux-${TARGETARCH} /usr/local/bin/agentuse
COPY agentuse-proxy-linux-${TARGETARCH} /usr/local/bin/agentuse-proxy
RUN mkdir -p /data/.agentuse && chown -R 65532:65532 /data && chmod 700 /data/.agentuse
WORKDIR /data
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/agentuse"]
CMD ["daemon"]
