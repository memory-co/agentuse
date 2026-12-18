#!/usr/bin/env python3
"""Optional server-side node provider. Reads one JSON command on stdin."""
import hashlib
import json
import subprocess
import sys
import time


def call(*args):
    result = subprocess.run(args, check=True, capture_output=True, timeout=200)
    return json.loads(result.stdout or b"{}")


def machine(identity, scope, state):
    phase = {"running": "Running", "stopped": "Stopped", "terminated": "Stopped"}
    return dict(id=identity, scope=scope, phase=phase.get(state.lower(), "Unknown"))


def wait(check):
    for _ in range(40):
        value = check()
        if value:
            return value
        time.sleep(3)
    raise TimeoutError("provider did not converge")


class Driver:
    def __init__(self, request):
        self.profile = request["profile"]
        self.options = self.profile.get("options") or {}
        self.region = self.profile["region"]
        self.account = self.profile["account"]
        self.credential = self.profile["credentialRef"]
        self.cmd = request["command"]
        self.action = self.cmd["action"]
        self.previous = request.get("externalID")
        self.key = "au-" + hashlib.sha256(self.cmd["nodeID"].encode()).hexdigest()[:24]
        self.revision = str(self.cmd["revision"])
        self.name = self.key + "-" + self.revision
        self.stop = self.action in ("stop", "delete")

    def execute(self):
        provider = {"aws": self.aws, "aliyun": self.aliyun, "gcp": self.gcp}[self.profile["provider"]]
        if self.action == "list":
            return provider()
        if self.action not in ("stop", "delete", "start", "renew"):
            raise ValueError("unsupported cloud action")
        self.app, = self.cmd["spec"]["containers"]
        self.ports = self.app.get("ports", [])
        if self.action == "renew":
            if not self.previous:
                raise ValueError("no existing workload")
            external = self.previous
        else:
            external = provider()
        if self.stop:
            return {"phase": "Stopped"}
        return dict(phase="Running", externalID=external,
                    containers=[dict(name=self.app["name"], containerID=external,
                                     state="running", ready=True)])

    def aws(self):
        def aws(*args):
            return call("aws", "--region", self.region, "--profile", self.credential,
                        "--output", "json", "--no-cli-pager", *args)

        if aws("sts", "get-caller-identity")["Account"] != self.account:
            raise ValueError("account mismatch")
        if self.action == "list":
            return [machine(vm["InstanceId"], self.region, vm["State"]["Name"])
                    for r in aws("ec2", "describe-instances")["Reservations"]
                    for vm in r["Instances"] if vm["State"]["Name"] != "terminated"]
        opt = self.options
        cluster = ["--cluster", opt["cluster"]]
        tasks = aws("ecs", "list-tasks", *cluster, "--started-by", self.key)["taskArns"]
        if self.previous and self.previous not in tasks:
            tasks.append(self.previous)
        for arn in tasks:
            rows = aws("ecs", "describe-tasks", *cluster, "--tasks", arn)["tasks"]
            if not rows:
                continue
            row = rows[0]
            if row.get("startedBy") != self.key:
                raise ValueError("unexpected task owner")
            definition = row["taskDefinitionArn"]
            if not self.stop and definition.split("/")[-1].split(":")[0] == self.name:
                aws("ecs", "wait", "tasks-running", *cluster, "--tasks", arn)
                return arn
            if row["lastStatus"] != "STOPPED":
                aws("ecs", "stop-task", *cluster, "--task", arn)
                aws("ecs", "wait", "tasks-stopped", *cluster, "--tasks", arn)
            if definition.split("/")[-1].startswith(self.key + "-"):
                aws("ecs", "deregister-task-definition", "--task-definition", definition)
        if self.stop:
            return
        container = dict(name=self.app["name"], image=self.app["image"], essential=True,
                         portMappings=[dict(containerPort=p["containerPort"], protocol=p["protocol"].lower())
                                       for p in self.ports])
        definition = aws("ecs", "register-task-definition", "--family", self.name,
                         "--requires-compatibilities", "FARGATE", "--network-mode", "awsvpc",
                         "--cpu", opt.get("cpu", "256"), "--memory", opt.get("memory", "512"),
                         "--execution-role-arn", opt["executionRole"],
                         "--container-definitions", json.dumps([container]))
        network = dict(subnets=[opt["subnet"]], securityGroups=[opt["securityGroup"]], assignPublicIp="DISABLED")
        task = aws("ecs", "run-task", *cluster, "--launch-type", "FARGATE",
                   "--started-by", self.key, "--client-token", self.name,
                   "--task-definition", definition["taskDefinition"]["taskDefinitionArn"],
                   "--network-configuration", json.dumps(dict(awsvpcConfiguration=network)))
        arn = task["tasks"][0]["taskArn"]
        aws("ecs", "wait", "tasks-running", *cluster, "--tasks", arn)
        return arn

    def aliyun(self):
        def api(service, action, *args):
            return call("aliyun", service, action, "--profile", self.credential,
                        "--RegionId", self.region, *args)

        if call("aliyun", "sts", "GetCallerIdentity", "--profile", self.credential)["AccountId"] != self.account:
            raise ValueError("account mismatch")
        if self.action == "list":
            result = []
            page = 1
            while True:
                rows = api("ecs", "DescribeInstances", "--PageNumber", str(page), "--PageSize", "100")
                result.extend(machine(vm["InstanceId"], self.region, vm["Status"])
                              for vm in rows["Instances"]["Instance"])
                if page * 100 >= rows["TotalCount"]:
                    return result
                page += 1

        def groups():
            rows = api("eci", "DescribeContainerGroups", "--Tag.1.Key", "agentuse",
                       "--Tag.1.Value", self.key)
            if rows.get("NextToken"):
                raise ValueError("unexpected number of container groups")
            return {g["ContainerGroupId"]: g for g in rows["ContainerGroups"]
                    if g["ContainerGroupName"].startswith(self.key + "-")}

        current = None
        for uid, row in groups().items():
            if not self.stop and row["ContainerGroupName"] == self.name:
                current = uid
                continue
            api("eci", "DeleteContainerGroup", "--ContainerGroupId", uid)
            wait(lambda: uid not in groups())
        if self.stop:
            return
        if not current:
            args = []
            for i, port in enumerate(self.ports, 1):
                flag = f"--Container.1.Port.{i}."
                args.extend([flag + "Port", str(port["containerPort"]), flag + "Protocol", port["protocol"]])
            row = api("eci", "CreateContainerGroup", "--ContainerGroupName", self.name,
                      "--ClientToken", self.name, "--Tag.1.Key", "agentuse", "--Tag.1.Value", self.key,
                      "--VSwitchId", self.options["vSwitch"], "--SecurityGroupId", self.options["securityGroup"],
                      "--Container.1.Name", self.app["name"], "--Container.1.Image", self.app["image"],
                      "--Cpu", self.options.get("cpu", "1"), "--Memory", self.options.get("memory", "2"), *args)
            current = row["ContainerGroupId"]
        wait(lambda: groups().get(current, {}).get("Status") == "Running")
        return current

    def gcp(self):
        def google(*args):
            return call("gcloud", "--project=" + self.account, "--account=" + self.credential,
                        "--quiet", "--format=json", *args)

        if self.action == "list":
            rows = google("compute", "instances", "list", "--filter=zone:" + self.region + "-*")
            return [machine(vm["id"], vm["zone"].split("/")[-1], vm["status"]) for vm in rows
                    if vm["zone"].split("/")[-1].startswith(self.region + "-")]
        region = "--region=" + self.region
        rows = google("run", "services", "list", region)
        owned = False
        for row in rows:
            meta = row["metadata"]
            if meta["name"] != self.key:
                continue
            labels = meta.get("labels", {})
            if labels.get("agentuse") != self.key:
                raise ValueError("unexpected service owner")
            owned = True
            if not self.stop and labels.get("revision") == self.revision:
                if any(c["type"] == "Ready" and c["status"] == "True" for c in row["status"]["conditions"]):
                    return self.key
        if self.stop:
            if owned:
                google("run", "services", "delete", self.key, region)
            return
        port, = self.ports
        google("run", "deploy", self.key, region, "--image=" + self.app["image"],
               "--port=" + str(port["containerPort"]), "--ingress=internal",
               "--no-allow-unauthenticated", "--service-account=" + self.options["serviceAccount"],
               "--labels=agentuse=" + self.key + ",revision=" + self.revision)
        return self.key


if __name__ == "__main__":
    print(json.dumps(Driver(json.load(sys.stdin)).execute()))
