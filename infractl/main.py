# Appended to the selected adapter by the embedded runner.
os.umask(0o077)
try:
    request = json.load(sys.stdin)
    if request["apiVersion"] != "infra.agentuse.net/v1":
        raise ValueError("unsupported protocol")
    print(json.dumps(Adapter(request).execute()))
except Exception:
    sys.exit(1)
