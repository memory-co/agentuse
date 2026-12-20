"""Shared prelude for one isolated infractl invocation."""
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import time


def call(*args):
    result = subprocess.run(args, check=True, capture_output=True, timeout=200)
    return json.loads(result.stdout or b"{}")


def candidate(identity, scope, state, name="", **details):
    phase = {"running": "Running", "stopped": "Stopped", "terminated": "Stopped"}
    return dict(id=str(identity), scope=scope, name=name or str(identity), phase=phase.get(state.lower(), "Unknown"), **details)


def wait(check):
    for _ in range(40):
        value = check()
        if value:
            return value
        time.sleep(3)
    raise TimeoutError("provider did not converge")


class BaseAdapter:
    def __init__(self, request):
        self.profile = request["profile"]
        self.options = self.profile.get("options") or {}
        self.region = self.profile["region"]
        self.account = self.profile["account"]
        self.auth = self.profile["authType"]
        self.secret = self.profile.get("credentials") or {}
        self.cmd = request["command"]
        self.action = self.cmd["action"]
        self.previous = request.get("externalID")
        self.key = "au-" + hashlib.sha256(self.cmd.get("nodeID", "").encode()).hexdigest()[:24]
        self.revision = str(self.cmd.get("revision", 0))
        self.name = self.key + "-" + self.revision
        self.stop = self.action in ("stop", "delete")

    def configure(self):
        # Server supplies an empty, per-invocation HOME for stored credentials.
        if self.auth == "ambient":
            return
        self.authenticate(self.secret, Path(os.environ["HOME"]))

    def execute(self):
        self.configure()
        if self.action == "get":
            self.action = "list"
            matches = [r for r in self.perform() if r["id"] == self.previous]
            if len(matches) != 1:
                raise ValueError("missing or ambiguous resource")
            return matches[0]
        if self.action in ("list", "verify", "regions"):
            return self.perform()
        if self.action not in ("stop", "delete", "start", "restart", "apply"):
            raise ValueError("unsupported cloud action")
        self.app, = self.cmd["spec"]["containers"]
        self.ports = self.app.get("ports", [])
        external = self.perform()
        if self.stop:
            return {"phase": "Stopped"}
        return dict(phase="Running", externalID=external,
                    containers=[dict(name=self.app["name"], containerID=external,
                                     state="running", ready=True)])
