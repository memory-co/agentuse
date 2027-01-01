"""Run on the Docker parent with a trusted AgentUse bearer-token kubeconfig."""
import argparse
from contextlib import ExitStack
import json
from pathlib import Path
import secrets
import subprocess
import time
import urllib.request


def command(*args, stdin=None):
    return subprocess.check_output(args, input=stdin, text=True, timeout=40).strip()


def kubectl(*args, stdin=None):
    return command("kubectl", "-n", "default", *args, stdin=stdin)


def wait_for(check):
    for _ in range(60):
        result = check()
        if result:
            return result
        time.sleep(1)
    raise TimeoutError(check.__name__)


def main(parent):
    config = json.loads(kubectl("config", "view", "--minify", "--raw", "-o", "json"))
    server = config["clusters"][0]["cluster"]["server"].rstrip("/")
    if not server.startswith("https://"):
        raise ValueError("Use a trusted HTTPS AgentUse endpoint")
    token = config["users"][0]["user"]["token"]

    def api(path, body=None, method=None):
        req = urllib.request.Request(
            server + "/apis/agentuse.net/v1/namespaces/default/" + path,
            method=method, data=None if body is None else json.dumps(body).encode(),
            headers={"Authorization": "Bearer " + token,
                     "Accept": "application/vnd.agentuse.dto+json", "Content-Type": "application/json"})
        with urllib.request.urlopen(req, timeout=20) as response:
            return json.loads(response.read() or "{}")

    name = "pod-test-" + secrets.token_hex(6)
    template = Path(__file__).with_name("node.yaml").read_text()
    manifest = template.replace("client-pod-smoke", name).replace("worker-01", json.dumps(parent))

    def status():
        return json.loads(kubectl("get", "nodes.agentuse.net", name, "-o", "json"))["status"]

    def ready():
        state = status()
        if state["phase"] == "Failed":
            raise RuntimeError(state.get("conditions"))
        members = {c["name"]: c["containerID"] for c in state["containers"] if c["ready"]}
        if state["phase"] == "Running" and set(members) == {"client", "harness"}:
            return members

    def delete(resource, resource_name):
        print(kubectl("delete", resource + ".agentuse.net", resource_name, "--wait=false"))

    with ExitStack() as cleanup:
        print(kubectl("apply", "-f", "-", stdin=manifest))
        cleanup.callback(delete, "nodes", name)
        members = wait_for(ready)
        print(kubectl("apply", "-f", "-", stdin=manifest))
        assert members == ready()
        client, harness = members["client"], members["harness"]
        a, b = json.loads(command("docker", "inspect", client, harness))
        network = a["HostConfig"]["NetworkMode"]
        assert network.startswith("container:") and network == b["HostConfig"]["NetworkMode"]
        owner = a["Config"]["Labels"]["agentuse.node"]
        assert owner and owner == b["Config"]["Labels"]["agentuse.node"]
        setup = api("devices", {"name": name, "target_node_id": status()["sn"], "access": []})
        device = setup["id"].replace("_", "-")
        cleanup.callback(delete, "devices", device)
        command("docker", "exec", "-i", client, "agentuse", "register", "-server", server,
                "-workspace", "default", "-profile", "pod", "-server-pin", setup["setup_server_pin"],
                stdin=setup["setup_token"] + "\n")
        command("docker", "exec", harness, "test", "!", "-e", "/data/.agentuse/profiles")

        def connected():
            state = status()
            return (any(c["deviceID"] == setup["id"] and c["connected"] for c in state["connections"])
                    and any(h["name"] == "codex" and h["available"] for h in state["harnesses"]))

        wait_for(connected)
        target = {"device": device, "harness": "codex"}
        agent = {"apiVersion": "agentuse.net/v1", "kind": "Agent", "metadata": {"name": name},
                 "spec": {"displayName": name, "access": [], "manager": target, "executors": [target]}}
        print(kubectl("apply", "-f", "-", stdin=json.dumps(agent)))
        cleanup.callback(delete, "agents", name)
        for turn in (1, 2):
            marker = "POD_TEST_" + secrets.token_hex(8)
            message = {"prompt": "Please echo " + marker, "to_agent_ids": [name]}
            if turn == 1:
                result = api("conversations", dict(message, title=name, mode="single"))
                conversation = result["conversation"]["id"]
                path = "conversations/" + conversation
                cleanup.callback(api, path, method="DELETE")
            else:
                api(path + "/messages", message)

            def finished():
                detail = api(path)
                runs = detail["runs"]
                if any(r["status"] in ("failed", "cancelled", "canceled") for r in runs):
                    raise RuntimeError("Run failed or cancelled")
                if len(runs) == turn and all(r["status"] == "completed" for r in runs):
                    return detail

            detail = wait_for(finished)
            assert all(r["device_id"] == setup["id"] and r["harness"] == "codex" for r in detail["runs"])
            reply = detail["messages"][-1]
            assert reply["author_role"] == "agent" and reply["content"].strip() == "ACK " + marker
            print("turn", turn, reply["content"].strip())
        root = command("docker", "exec", client, "find", "/data/.agentuse/workspace", "-type",
                       "d", "-path", "*/" + conversation + "/workspace")
        assert root.startswith("/data/.agentuse/workspace/") and "\n" not in root
        command("docker", "exec", "-i", client, "tee", root + "/client.txt", stdin=marker)
        command("docker", "exec", harness, "cp", root + "/client.txt", root + "/harness.txt")
        assert command("docker", "exec", client, "cat", root + "/harness.txt") == marker
        print("shared network, private profiles and workspace round trip OK")

    def removed():
        selector = "label=agentuse.node=" + owner
        return (not kubectl("get", "nodes.agentuse.net", name, "--ignore-not-found", "-o", "name")
                and not command("docker", "ps", "-aq", "--filter", selector)
                and not command("docker", "volume", "ls", "-q", "--filter", selector))

    wait_for(removed)
    print("cleanup OK")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("parent", help="metadata.name of the Docker host Node")
    main(parser.parse_args().parent)
