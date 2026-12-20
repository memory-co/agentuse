import unittest
import os
import tempfile
import json
from pathlib import Path
from unittest.mock import patch

import runtime


def Driver(req):
    name = req["profile"]["provider"]
    source = Path(__file__).parent / "adapters" / name / "adapter.py"
    # Load the adapter against the same runtime prelude as the Go runner.
    exec(source.read_text(), vars(runtime))
    return runtime.Adapter(req)



def request(provider, action="list"):
    profile = dict(provider=provider, account="acct", region="example-1", authType="ambient",
                   options=dict(vSwitch="vpc", securityGroup="sg", cluster="cluster", subnet="subnet",
                                executionRole="execution", serviceAccount="app"))
    app = dict(name="web", image="registry/web", ports=[dict(containerPort=8080, protocol="TCP")])
    return dict(profile=profile, command=dict(action=action, nodeID="node_123", revision=2,
                                              spec=dict(type="machine" if action=="list" else "container", containers=[app])))


class Providers(unittest.TestCase):
    @patch("runtime.call")
    def test_account_and_region_discovery(self, call):
        for platform, identity, regions in [
            ("aws", {"Account": "acct"}, {"Regions": [{"RegionName": "example-1"}]}),
            ("aliyun", {"AccountId": "acct"}, {"Regions": {"Region": [{"RegionId": "example-1"}]}}),
            ("gcp", {"projectId": "acct"}, [{"name": "example-1", "status": "UP"}]),
        ]:
            if platform != "gcp":
                req = request(platform, "verify")
                req["profile"]["account"] = ""
                call.side_effect = [identity]
                self.assertEqual(Driver(req).execute(), {"account": "acct"})
            call.side_effect = [identity, regions]
            self.assertEqual(Driver(request(platform, "regions")).execute(), ["example-1"])

    @patch("runtime.call")
    def test_inventory(self, call):
        call.side_effect = [{"Account": "acct"}, {"Reservations": [{"Instances": [
            {"InstanceId": "vm", "State": {"Name": "running"}}]}]}]
        self.assertEqual(Driver(request("aws")).execute()[0]["phase"], "Running")
        call.side_effect = [{"AccountId": "acct"}, {"TotalCount": 1, "Instances": {"Instance": [
            {"InstanceId": "vm", "Status": "Stopped"}]}}]
        self.assertEqual(Driver(request("aliyun")).execute()[0]["phase"], "Stopped")
        call.side_effect = [{"projectId": "acct"}, [{"id": "vm", "zone": "zones/example-1-a", "status": "RUNNING"}]]
        self.assertEqual(Driver(request("gcp")).execute()[0]["scope"], "example-1-a")

    @patch("runtime.call")
    def test_managed_launch(self, call):
        call.side_effect = [{"Account": "acct"}, {"taskArns": []},
                            {"taskDefinition": {"taskDefinitionArn": "td"}}, {"tasks": [{"taskArn": "t"}]}, {}]
        self.assertEqual(Driver(request("aws", "start")).execute()["externalID"], "t")
        self.assertIn("DISABLED", str(call.call_args_list[-2]))
        driver = Driver(request("aliyun", "start"))
        call.side_effect = [{"AccountId": "acct"}, {"ContainerGroups": []}, {"ContainerGroupId": "g"},
                            {"ContainerGroups": [{"ContainerGroupId": "g", "ContainerGroupName": driver.name,
                                                  "Status": "Running"}]}]
        self.assertEqual(driver.execute()["externalID"], "g")
        call.side_effect = [{"projectId": "acct"}, [], {}]
        self.assertEqual(Driver(request("gcp", "start")).execute()["phase"], "Running")
        self.assertIn("--ingress=internal", call.call_args.args)

    @patch("runtime.call")
    def test_guard_wrong_account_or_unmanaged_service(self, call):
        call.side_effect = [{"Account": "wrong"}]
        with self.assertRaises(ValueError):
            Driver(request("aws", "start")).execute()
        driver = Driver(request("gcp", "delete"))
        call.side_effect = [{"projectId": "acct"}, [{"metadata": {"name": driver.key}}]]
        with self.assertRaises(ValueError):
            driver.execute()

    @patch("runtime.call")
    def test_container_inventory(self, call):
        for cloud, responses in [
            ("aws", [{"Account": "acct"}, {"taskArns": ["t"]},
                     {"tasks": [{"taskArn": "t", "lastStatus": "RUNNING"}]}]),
            ("aliyun", [{"AccountId": "acct"}, {"ContainerGroups": [], "NextToken": "next"},
                        {"ContainerGroups": [{"ContainerGroupId": "g", "ContainerGroupName": "web", "Status": "Running"}]}]),
            ("gcp", [{"projectId": "acct"}, [{"metadata": {"name": "web"},
                                            "status": {"conditions": [{"type": "Ready", "status": "True"}]}}]])]:
            req = request(cloud)
            req["command"]["spec"]["type"] = "container"
            call.side_effect = responses
            self.assertEqual(Driver(req).execute()[0]["phase"], "Running")

    @patch.dict(os.environ)
    @patch("runtime.call")
    def test_credentials(self, call):
        with tempfile.TemporaryDirectory() as home:
            os.environ["HOME"] = home
            req = request("aws", "verify")
            req["profile"].update(authType="assume_role", credentials=dict(
                accessKey="key", secretKey="private", roleArn="arn:role"))
            call.side_effect = [{"Credentials": {"AccessKeyId": "issued", "SecretAccessKey": "sk",
                                                "SessionToken": "sts"}}, {"Account": "acct"}]
            self.assertEqual(Driver(req).execute()["account"], "acct")
            self.assertEqual(os.environ["AWS_SESSION_TOKEN"], "sts")
            req["profile"]["provider"] = "aliyun"
            call.side_effect = [{"AccountId": "acct"}]
            Driver(req).execute()
            profile = json.loads((Path(home) / ".aliyun/config.json").read_text())
            self.assertEqual(profile["profiles"][0]["mode"], "RamRoleArn")
            self.assertNotIn("private", str(call.call_args_list))
            req["profile"].update(provider="gcp", authType="service_account",
                                  credentials={"serviceAccount": '{"type":"service_account","token_uri":"https://example.test"}'})
            with self.assertRaises(ValueError):
                Driver(req).execute()

    @patch("runtime.subprocess.run")
    @patch("runtime.call")
    def test_local_docker_ownership_and_retries(self, call, run):
        req = request("local", "apply")
        req["profile"] = dict(provider="local", account="engine", region="local", authType="docker")
        req["externalID"] = "unrelated"
        adapter = Driver(req)
        call.return_value = "other"
        with self.assertRaises(ValueError):
            adapter.execute()
        run.assert_not_called()

        current = dict(id="a" * 64, name=adapter.name, state="running")
        call.side_effect = ["engine", True]
        run.return_value.stdout = json.dumps(current).encode()
        self.assertEqual(Driver(req).execute()["externalID"], current["id"])
        self.assertEqual(run.call_count, 1)
        self.assertIn("label=net.agentuse.infractl.node=" + adapter.key, run.call_args.args[0])

        req["command"]["action"] = "delete"
        call.side_effect = ["engine"] * 3
        for name in ["unrelated", adapter.key + "-3"]:
            run.return_value.stdout = json.dumps(dict(current, name=name)).encode()
            with self.assertRaises(ValueError):
                Driver(req).execute()
        self.assertEqual(run.call_count, 3)
        run.return_value.stdout = json.dumps(current).encode()
        self.assertEqual(Driver(req).execute()["phase"], "Stopped")
        self.assertEqual(run.call_args.args[0][-1], current["id"])
