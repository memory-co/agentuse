"""Smoke test with real Codex, a loopback Responses API stub and no API key."""
import http.server
import json
import os
from pathlib import Path
import re
import shutil
import socketserver
import subprocess
import threading
import uuid


class Responses(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        if self.path != "/v1/responses":
            return self.send_error(404)
        body = self.rfile.read(int(self.headers["Content-Length"]))
        markers = re.findall(rb"POD_TEST_[a-f0-9]{16}", body)
        text = "ACK " + (markers[-1].decode() if markers else "missing marker")
        message = dict(id="msg_" + uuid.uuid4().hex, type="message", role="assistant")
        response = dict(id="resp_" + uuid.uuid4().hex, object="response")
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.end_headers()

        def event(kind, **data):
            payload = json.dumps(dict(type=kind, **data))
            self.wfile.write(f"event: {kind}\ndata: {payload}\n\n".encode())

        event("response.created", response=dict(response, status="in_progress"))
        event("response.output_item.added", output_index=0, item=dict(message, content=[]))
        event("response.output_text.delta", output_index=0, content_index=0,
              item_id=message["id"], delta=text)
        message.update(status="completed", content=[dict(type="output_text", text=text)])
        event("response.output_item.done", output_index=0, item=message)
        event("response.completed", response=dict(response, status="completed", output=[message]))


class Codex(socketserver.BaseRequestHandler):
    def handle(self):
        # Never accept executable names, shell commands or flags over the network.
        subprocess.run(["codex", "app-server", "--listen", "stdio://",
                        "-c", "allow_login_shell=false",
                        "-c", 'shell_environment_policy.inherit="all"'],
                       stdin=self.request, stdout=self.request, check=True)


if __name__ == "__main__":
    tools = Path("/opt/harness")
    (tools / "bin").mkdir(exist_ok=True)
    # Docker creates emptyDir volumes as root. Drop privileges before starting Codex.
    for directory in [Path("/data"), Path("/data/.agentuse/workspace")]:
        os.chown(directory, 65532, 65532)
    shutil.copy("/bridge.py", tools / "bin/codex")
    version = (tools / "version").open("w")
    os.setgroups([])
    os.setgid(65532)
    os.setuid(65532)
    config = Path("/data/.codex")
    config.mkdir(exist_ok=True)
    (config / "config.toml").write_text('''model_provider = "fixture"
model = "gpt-5.4"
[model_providers.fixture]
name = "Local smoke test"
base_url = "http://127.0.0.1:19527/v1"
wire_api = "responses"
requires_openai_auth = false
supports_websockets = false
''')
    api = http.server.ThreadingHTTPServer(("127.0.0.1", 19527), Responses)
    threading.Thread(target=api.serve_forever, daemon=True).start()
    socketserver.ThreadingTCPServer.allow_reuse_address = True
    with socketserver.ThreadingTCPServer(("127.0.0.1", 19526), Codex) as server:
        with version:
            version.write(subprocess.check_output(["codex", "--version"], text=True))
        server.serve_forever()
