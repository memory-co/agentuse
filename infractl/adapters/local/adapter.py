import re


class Adapter(BaseAdapter):
    # Only the Server's local daemon. Never accept a host, context or flags
    # from a namespace, and never project environment, labels or commands.
    docker = ("docker", "--host=unix:///var/run/docker.sock")
    owner = "net.agentuse.infractl.node"

    def authenticate(self, secret, home):
        if self.auth != "docker" or secret or self.region != "local":
            raise ValueError("expected local Docker")

    def containers(self, *filters):
        fmt = '{"id":{{json .ID}},"name":{{json .Names}},"state":{{json .State}},"image":{{json .Image}}}'
        result = subprocess.run([*self.docker, "container", "ls", "--all", "--no-trunc",
                                 "--format", fmt, *filters], check=True, capture_output=True, timeout=30)
        rows = [json.loads(line) for line in result.stdout.splitlines()]
        if any(not re.fullmatch("[0-9a-f]{64}", row["id"]) for row in rows):
            raise ValueError("expected full Docker container IDs")
        return rows

    def perform(self):
        account = call(*self.docker, "info", "--format", "{{json .ID}}")
        if not account or not isinstance(account, str):
            raise ValueError("missing daemon identity")
        if self.action == "verify":
            return {"account": account}
        if self.account != account:
            raise ValueError("Docker daemon changed")
        if self.action == "regions":
            return ["local"]
        if self.action == "list":
            return [candidate(row["id"], self.region,
                              "stopped" if row["state"] in ("created", "dead", "exited") else row["state"],
                              row["name"], model=row["image"]) for row in self.containers()]

        # Recover deployments after lost responses. Never mutate by name or
        # by a caller-provided external ID, even if a name collides.
        owned = self.containers("--filter", "label=" + self.owner + "=" + self.key)
        current = None
        for row in owned:
            prefix, _, revision = row["name"].rpartition("-")
            if prefix != self.key or not revision.isdecimal() or int(revision) > int(self.revision):
                raise ValueError("unexpected container generation")
        for row in owned:
            if not self.stop and row["name"] == self.name:
                current = row
            else:
                call_remove = [*self.docker, "container", "rm", "--force", "--volumes", row["id"]]
                subprocess.run(call_remove, check=True, capture_output=True, timeout=30)
        if self.stop:
            return

        if current is None:
            args = [*self.docker, "container", "create", "--name", self.name,
                    "--label", self.owner + "=" + self.key, "--restart", "unless-stopped"]
            for port in self.ports:
                args.extend(["--expose", str(port["containerPort"]) + "/" + port["protocol"].lower()])
            result = subprocess.run([*args, "--", self.app["image"]], check=True, capture_output=True, timeout=180)
            current = {"id": result.stdout.decode().strip(), "state": "created"}
        uid = current["id"]
        if not re.fullmatch("[0-9a-f]{64}", uid):
            raise ValueError("invalid Docker container ID")
        if current["state"] != "running":
            subprocess.run([*self.docker, "container", "start", uid], check=True, capture_output=True, timeout=30)
        if not call(*self.docker, "container", "inspect", "--format", "{{json .State.Running}}", uid):
            raise ValueError("container is not running")
        return uid
