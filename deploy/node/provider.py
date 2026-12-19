#!/usr/bin/env python3
"""Optional server-side node provider. Reads one JSON command on stdin."""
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


class Driver:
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
        secret = self.secret
        home = Path(os.environ["HOME"])
        if self.profile["provider"] == "aws":
            os.environ.update(AWS_ACCESS_KEY_ID=secret["accessKey"],
                              AWS_SECRET_ACCESS_KEY=secret["secretKey"],
                              AWS_EC2_METADATA_DISABLED="true")
            if self.auth == "token":
                os.environ["AWS_SESSION_TOKEN"] = secret["token"]
        elif self.profile["provider"] == "aliyun":
            mode = {"access_key": "AK", "token": "StsToken", "assume_role": "RamRoleArn"}[self.auth]
            config = dict(name="agentuse", mode=mode, region_id=self.region,
                          access_key_id=secret["accessKey"], access_key_secret=secret["secretKey"],
                          sts_token=secret.get("token", ""), ram_role_arn=secret.get("roleArn", ""),
                          ram_session_name="agentuse", output_format="json", language="en")
            directory = home / ".aliyun"
            directory.mkdir(mode=0o700)
            (directory / "config.json").write_text(json.dumps(dict(current="agentuse", profiles=[config])))
        else:
            # Never accept arbitrary credential types, external commands or endpoints.
            raw = json.loads(secret["serviceAccount"])
            if (raw["type"] != "service_account" or raw["token_uri"] != "https://oauth2.googleapis.com/token"
                    or raw.get("universe_domain", "googleapis.com") != "googleapis.com"):
                raise ValueError("invalid service account key")
            key = {k: raw[k] for k in ("type", "private_key", "private_key_id", "client_email",
                                       "client_id", "project_id", "token_uri")}
            path = home / "account.json"
            path.write_text(json.dumps(key))
            os.environ["CLOUDSDK_AUTH_CREDENTIAL_FILE_OVERRIDE"] = str(path)

    def execute(self):
        self.configure()
        provider = {"aws": self.aws, "aliyun": self.aliyun, "gcp": self.gcp}[self.profile["provider"]]
        if self.action in ("list", "verify", "regions"):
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
            return call("aws", "--region", self.region,
                        "--output", "json", "--no-cli-pager", *args)

        if self.auth == "assume_role":
            creds = aws("sts", "assume-role", "--role-arn", self.secret["roleArn"],
                        "--role-session-name", "agentuse")["Credentials"]
            os.environ.update(AWS_ACCESS_KEY_ID=creds["AccessKeyId"],
                              AWS_SECRET_ACCESS_KEY=creds["SecretAccessKey"],
                              AWS_SESSION_TOKEN=creds["SessionToken"])
        account = aws("sts", "get-caller-identity")["Account"]
        if self.action == "verify":
            return {"account": account}
        if not self.account or account != self.account:
            raise ValueError("account mismatch")
        if self.action == "regions":
            return [r["RegionName"] for r in aws("ec2", "describe-regions")["Regions"]]
        if self.action == "list":
            if self.cmd["spec"]["type"] == "container":
                result = []
                clusters = ([self.options["cluster"]] if self.options.get("cluster")
                            else aws("ecs", "list-clusters")["clusterArns"])
                for cluster in clusters:
                    tasks = aws("ecs", "list-tasks", "--cluster", cluster)["taskArns"]
                    for start in range(0, len(tasks), 100):
                        batch = aws("ecs", "describe-tasks", "--cluster", cluster,
                                    "--tasks", *tasks[start:start + 100])
                        result.extend(candidate(t["taskArn"], self.region, t["lastStatus"], t.get("group"),
                                                zone=t.get("availabilityZone"), model=t.get("launchType"))
                                      for t in batch["tasks"])
                return result
            return [candidate(vm["InstanceId"], self.region, vm["State"]["Name"],
                              next((t["Value"] for t in vm.get("Tags", []) if t["Key"] == "Name"), ""),
                              zone=vm.get("Placement", {}).get("AvailabilityZone"), model=vm.get("InstanceType"),
                              privateIP=vm.get("PrivateIpAddress"), publicIP=vm.get("PublicIpAddress"))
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
            return call("aliyun", service, action,
                        "--RegionId", self.region, *args)

        account = str(call("aliyun", "sts", "GetCallerIdentity", "--region", self.region)["AccountId"])
        if self.action == "verify":
            return {"account": account}
        if not self.account or account != self.account:
            raise ValueError("account mismatch")
        if self.action == "regions":
            regions = call("aliyun", "ecs", "DescribeRegions", "--region", self.region)
            return [r["RegionId"] for r in regions["Regions"]["Region"]]
        if self.action == "list":
            result = []
            if self.cmd["spec"]["type"] == "container":
                args = []
                while True:
                    rows = api("eci", "DescribeContainerGroups", *args)
                    result.extend(candidate(g["ContainerGroupId"], self.region, g["Status"],
                                            g["ContainerGroupName"], zone=g.get("ZoneId"),
                                            privateIP=g.get("IntranetIp"), publicIP=g.get("InternetIp"))
                                  for g in rows["ContainerGroups"])
                    if not rows.get("NextToken"):
                        return result
                    args = ["--NextToken", rows["NextToken"]]
            page = 1
            while True:
                rows = api("ecs", "DescribeInstances", "--PageNumber", str(page), "--PageSize", "100")
                result.extend(candidate(vm["InstanceId"], self.region, vm["Status"], vm.get("InstanceName"),
                                      model=vm.get("InstanceType"), zone=vm.get("ZoneId"),
                                      privateIP=(vm.get("VpcAttributes", {}).get("PrivateIpAddress", {}).get("IpAddress") or [None])[0],
                                      publicIP=vm.get("EipAddress", {}).get("IpAddress") or
                                      (vm.get("PublicIpAddress", {}).get("IpAddress") or [None])[0])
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
            return call("gcloud", "--project=" + self.account,
                        "--quiet", "--format=json", *args)

        if google("projects", "describe", self.account)["projectId"] != self.account:
            raise ValueError("project mismatch")
        if self.action == "verify":
            return {"account": self.account}
        if self.action == "regions":
            return [r["name"] for r in google("compute", "regions", "list") if r.get("status") == "UP"]
        if self.action == "list":
            if self.cmd["spec"]["type"] == "container":
                result = []
                for service in google("run", "services", "list", "--region=" + self.region):
                    conditions = service.get("status", {}).get("conditions", [])
                    ready = any(c["type"] == "Ready" and c["status"] == "True" for c in conditions)
                    result.append(candidate(service["metadata"]["name"], self.region,
                                            "running" if ready else "unknown"))
                return result
            rows = google("compute", "instances", "list", "--filter=zone:" + self.region + "-*")
            return [candidate(vm["id"], vm["zone"].split("/")[-1], vm["status"], vm.get("name"),
                              model=vm.get("machineType", "").split("/")[-1], zone=vm["zone"].split("/")[-1],
                              privateIP=(vm.get("networkInterfaces") or [{}])[0].get("networkIP"),
                              publicIP=next((a.get("natIP") for nic in vm.get("networkInterfaces", [])
                                             for a in nic.get("accessConfigs", []) if a.get("natIP")), None)) for vm in rows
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
    os.umask(0o077)
    try:
        print(json.dumps(Driver(json.load(sys.stdin)).execute()))
    except Exception:
        sys.exit("cloud driver request failed")
