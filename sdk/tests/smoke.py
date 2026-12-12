"""Exercise the three SDKs against one isolated, short-lived Server."""

import io
import os
import re
import socket
import subprocess
import sys
import tempfile
import time
import zipfile
from pathlib import Path

SDK = Path(__file__).resolve().parents[1]
ROOT = SDK.parent
sys.path.insert(0, str(SDK / "python"))

from agentuse import AgentuseError, Client, Upload


def python_test(client):
    api = client.api()
    user = api.get_current_user()
    assert client.me(None)["id"] == user["id"]
    assert client.api(user["id"]).list_conversations() == []
    try:
        client.api("missing-sdk-user").list_conversations()
        raise AssertionError("acting as an unknown user must fail")
    except AgentuseError as exc:
        assert exc.status in (400, 403, 404)
    member = client.create_user("SDK member", "sdk-member@example.test")["user"]
    assert client.api(member["id"]).get_current_user()["id"] == member["id"]
    assert isinstance(api.list_pages(), list)
    device = client.create_device(None, "python")
    assert device["setup_server_pin"]
    assert client.get_resource_access(None, "devices", device["id"]) == []
    assert api.list_device_ports(id=device["id"])["ports"] == []
    conv = client.create_conversation(None, title="Python SDK", prompt="hello")
    cid = conv["conversation"]["id"]
    assert client.wait_conversation(None, cid, timeout=2)["messages"][0]["content"] == "hello"
    assert client.wait_message_runs(None, cid, conv["message"]["id"], timeout=2)["messages"]
    assert any(entry["conversation"]["id"] == cid for entry in api.list_inbox())
    api.mark_inbox_read(id=cid, body={"message_seq": conv["message"]["seq"]})
    item = api.create_issue(body={"title": "Test SDK"})
    assert api.get_issue(issue_id=str(item["issue"]["issue_id"])) == item
    view = api.save_view(
        body={"kind": "issue", "name": "Python", "config": {"layout": "list", "filters": []}}
    )
    assert api.list_views(kind="issue", key=view["key"])[0]["name"] == "Python"
    filters = [[{"field": "status", "value": "open"}]]
    assert api.update_view_filters(key=view["key"], body={"filters": filters})["config"]["filters"] == filters

    note = client.upload_attachment(None, cid, "note.txt", io.BytesIO(b"abcdef"))
    args = {"id": cid, "attachment_id": note["id"]}
    assert api.preview_attachment(**args)["kind"] == "text"
    assert api.preview_attachment_text(**args, offset=1, limit=4)["text"] == "bcde"
    with client.download_attachment(None, cid, note["id"]) as stream:
        assert stream.read() == b"abcdef"
    pdf = api.upload_attachment(id=cid, file=Upload("doc.pdf", io.BytesIO(b"%PDF-1.7\n%%EOF")))
    with api.preview_attachment_pdf(id=cid, attachment_id=pdf["id"], range="bytes=0-3") as resp:
        assert resp.status == 206 and resp.read() == b"%PDF"
    buf = io.BytesIO()
    with zipfile.ZipFile(buf, "w") as archive:
        archive.writestr("hello.txt", b"hello")
    buf.seek(0)
    asset = api.upload_asset(file=Upload("test.zip", buf), kind="file")
    page = api.preview_asset_zip(id=asset["id"], version=str(asset["current_version"]), limit=1)
    assert page["entries"][0]["name"] == "hello.txt"
    print("Python SDK passed", flush=True)


def run_server(server, tmp):
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        addr = "127.0.0.1:" + str(sock.getsockname()[1])
    log = tmp / "server.log"
    with log.open("w") as output:
        proc = subprocess.Popen(
            [server, "start", "--addr", addr, "--admin-email", "sdk@example.test", "--self-upgrade=false"],
            cwd=tmp,
            env=dict(os.environ, HOME=str(tmp)),
            stdout=output,
            stderr=subprocess.STDOUT,
        )
    try:
        url = "http://" + addr
        for _ in range(200):
            if proc.poll() is not None:
                raise RuntimeError("test server stopped before startup")
            match = re.search(r"管理员 API 令牌.*?: (\S+)", log.read_text())
            if match:
                client = Client(url, match[1], timeout=5)
                try:
                    client.me(None)
                    break
                except OSError:
                    pass
            time.sleep(0.1)
        else:
            raise RuntimeError("test server did not become ready")
        namespace = client.api().create_workspace(body={"name": "sdk-test"})["workspace_id"]
        scoped = Client(url, match[1], namespace=namespace)
        python_test(scoped)
        env = dict(os.environ, SDK_TEST_URL=url, SDK_TEST_TOKEN=match[1], SDK_TEST_NAMESPACE=namespace)
        subprocess.run(["node", "sdk/tests/smoke.mjs"], cwd=ROOT, env=env, check=True, timeout=60)
        subprocess.run(
            ["go", "test", "-count=1", "-run", "^TestSDKServer$", "./sdk/golang/api"],
            cwd=ROOT,
            env=env,
            check=True,
            timeout=180,
        )
        assert client.api().list_conversations() == [], "namespace isolation failed"
    finally:
        proc.terminate()
        try:
            proc.wait(timeout=10)
        except subprocess.TimeoutExpired:
            proc.kill()
            proc.wait()


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as directory:
        tmp = Path(directory)
        if len(sys.argv) > 1:
            server = Path(sys.argv[1]).resolve()
        else:
            server = tmp / "agentuse-server"
            subprocess.run(
                ["go", "build", "-o", server, "./server/cmd/agentuse-server"], cwd=ROOT, check=True
            )
        run_server(server, tmp)
