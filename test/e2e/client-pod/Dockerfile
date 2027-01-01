# Test fixture only. Supply the native Linux Codex binary, not its npm wrapper.
FROM python:3.12-slim-bookworm
RUN apt-get update && apt-get install -y --no-install-recommends bubblewrap && rm -rf /var/lib/apt/lists/*
COPY --chmod=0755 codex /usr/local/bin/codex
COPY --chmod=0755 bridge.py /bridge.py
COPY --chmod=0644 harness.py /harness.py
ENV HOME=/data
ENTRYPOINT ["python3", "-u", "/harness.py"]
