class Adapter(BaseAdapter):
    def authenticate(self, secret, home):
        os.environ.update(AWS_ACCESS_KEY_ID=secret["accessKey"],
                          AWS_SECRET_ACCESS_KEY=secret["secretKey"],
                          AWS_EC2_METADATA_DISABLED="true")
        if self.auth == "token":
            os.environ["AWS_SESSION_TOKEN"] = secret["token"]

    def perform(self):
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
