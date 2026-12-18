import unittest
from unittest.mock import patch

from provider import Driver


def request(provider, action="list"):
    profile = dict(provider=provider, account="acct", region="example-1", credentialRef="profile",
                   options=dict(vSwitch="vpc", securityGroup="sg", cluster="cluster", subnet="subnet",
                                executionRole="execution", serviceAccount="app"))
    app = dict(name="web", image="registry/web", ports=[dict(containerPort=8080, protocol="TCP")])
    return dict(profile=profile, command=dict(action=action, nodeID="node_123", revision=2,
                                              spec=dict(containers=[app])))


class Providers(unittest.TestCase):
    @patch("provider.call")
    def test_inventory(self, call):
        call.side_effect = [{"Account": "acct"}, {"Reservations": [{"Instances": [
            {"InstanceId": "vm", "State": {"Name": "running"}}]}]}]
        self.assertEqual(Driver(request("aws")).execute()[0]["phase"], "Running")
        call.side_effect = [{"AccountId": "acct"}, {"TotalCount": 1, "Instances": {"Instance": [
            {"InstanceId": "vm", "Status": "Stopped"}]}}]
        self.assertEqual(Driver(request("aliyun")).execute()[0]["phase"], "Stopped")
        call.side_effect = [[{"id": "vm", "zone": "zones/example-1-a", "status": "RUNNING"}]]
        self.assertEqual(Driver(request("gcp")).execute()[0]["scope"], "example-1-a")

    @patch("provider.call")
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
        call.side_effect = [[], {}]
        self.assertEqual(Driver(request("gcp", "start")).execute()["phase"], "Running")
        self.assertIn("--ingress=internal", call.call_args.args)

    @patch("provider.call")
    def test_guard_wrong_account_or_unmanaged_service(self, call):
        call.side_effect = [{"Account": "wrong"}]
        with self.assertRaises(ValueError):
            Driver(request("aws", "start")).execute()
        driver = Driver(request("gcp", "delete"))
        call.side_effect = [[{"metadata": {"name": driver.key}}]]
        with self.assertRaises(ValueError):
            driver.execute()
