class Adapter(BaseAdapter):
    def authenticate(self, secret, home):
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

    def perform(self):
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
