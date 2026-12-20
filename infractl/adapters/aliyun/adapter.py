class Adapter(BaseAdapter):
    def authenticate(self, secret, home):
        mode = {"access_key": "AK", "token": "StsToken", "assume_role": "RamRoleArn"}[self.auth]
        config = dict(name="agentuse", mode=mode, region_id=self.region,
                      access_key_id=secret["accessKey"], access_key_secret=secret["secretKey"],
                      sts_token=secret.get("token", ""), ram_role_arn=secret.get("roleArn", ""),
                      ram_session_name="agentuse", output_format="json", language="en")
        directory = home / ".aliyun"
        directory.mkdir(mode=0o700)
        (directory / "config.json").write_text(json.dumps(dict(current="agentuse", profiles=[config])))

    def perform(self):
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
