# agentuse-proxy

The standalone Go process opens named device-local HTTP ports to authorized AgentUse workspace users through a dedicated WebSocket.

## Server

By default each port opens at `/proxy/<preview-id>/` on the AgentUse site. No preview DNS or extra flags are needed. Use HTTPS for network deployments. Forward `/proxy/` unchanged and allow WebSocket upgrades on `/data` and preview routes. Ingress should preserve Host. Set `--public-url` to the browser-facing URL behind a reverse proxy.

The proxy strips the preview prefix, sets `X-Forwarded-Prefix`, scopes app cookies and rewrites local redirects. Configure the upstream to serve relative assets or use that prefix. For apps that need both isolation and full access to their own origin, configure a separate preview domain.

Set `--proxy-preview-domain` to switch all previews to independent HTTPS hosts. This mode requires an HTTPS public URL and a different registrable domain. Point wildcard DNS for the preview domain at the Server's HTTPS ingress and configure its wildcard TLS certificate. Route the main host and preview hosts to the same Server instance. Preserve the preview Host header, forward WebSocket upgrades for `/data` and preview paths, and allow streaming response bodies.

```sh
agentuse-server start \
  --public-url https://agentuse.example.com \
  --proxy-preview-domain preview.example.net
```

The same settings are available in `~/.agentuse/settings.yaml`.

```yaml
public_url: https://agentuse.example.com
proxy:
  preview_domain: preview.example.net
  stream_window_mib: 4
  max_streams: 16
```

Deployments can use `AGENTUSE_PROXY_PREVIEW_DOMAIN`, `AGENTUSE_PROXY_STREAM_WINDOW_MIB` and `AGENTUSE_PROXY_MAX_STREAMS`. For Helm deployments, supply the environment variables with `envFrom` and route the wildcard hosts to the existing Server Service. Leave the preview domain empty for path mode. The supported window range is 1–16 MiB per stream and the limit is 1–64 concurrent TCP streams per tunnel.

### Path preview security

**Upgrade notice: the CSP sandbox for path previews is now off by default.** All path previews share the main site origin. Scripts can read browser storage on the main site and call AgentUse APIs as the viewer. Use the default only if you trust every preview application and its dependencies.

```yaml
security:
  preview:
    sandbox: false
    no_referrer: false
```

- `sandbox` enables the CSP sandbox, restricting same-origin fetch, browser storage and WebSockets.
- `no_referrer` changes Referrer-Policy from `same-origin` to `no-referrer`. Some POST requests may fail origin checks.

Set each option independently in Server settings and restart. To retain the previous behavior, enable both before upgrading. The corresponding flags are `--security-preview-sandbox` and `--security-preview-no-referrer`. Environment variables are `AGENTUSE_SECURITY_PREVIEW_SANDBOX` and `AGENTUSE_SECURITY_PREVIEW_NO_REFERRER`. Separate-domain previews are unchanged. Preview authorization and Origin checks always apply.

## Device page

Install the Client and its companion with `setup.sh`. In **Devices → device details → Ports**, add an HTTP port such as `3000`. The Client starts a separate Proxy process for the device and reloads enabled ports. Use **Open preview** once the tunnel connects. Only the device owner can manage ports. Workspace sharing lets every member access the service, including endpoints that modify data.

To opt out locally, set `disable_device_ports: true` in the matching entry of `~/.agentuse/endpoints.yaml` and restart the Client. A manually started Proxy can run independently alongside the managed process.

## Manual setup

Register the AgentUse Client first. Use the `credentials_file` for this Server and workspace from `~/.agentuse/endpoints.yaml`. Run the proxy under the same operating-system account so it can read the registered credentials.

`proxy.yaml`

```yaml
server: https://agentuse.example.com
credentials: /path/to/device.json
forwards:
  web: 3000
  docs: "[::1]:4000"
```

```sh
agentuse-proxy --config proxy.yaml
```

The process checks the file about once per second. Adding, changing, or removing a forward updates its registration over the existing `/data` connection. Unchanged forwards keep their connections and WebSockets. A changed port keeps its preview URL. New requests go to the new port and requests already in progress can finish on the old one. Removing a forward takes its preview offline and closes its streams. Use `forwards: {}` to disable all forwards while keeping the process connected.

Publish the configuration by writing a complete file and renaming it into place. Invalid or missing files leave the last valid configuration in effect. Changes to `server`, `credentials`, `stream_window_mib` or `max_streams` require a restart. Use a Server that supports reload to apply updates on the live connection.

Command-line flags also work for static forwards or to override file values. A `--forward` overrides the file entry with the same name.

```sh
go build -o bin/agentuse-proxy ./agentuse-proxy

bin/agentuse-proxy \
  --server https://agentuse.example.com \
  --credentials /path/to/device.json \
  --forward web=3000 \
  --forward docs='[::1]:4000'
```

Repeat `--forward` to map up to 32 named ports from one proxy process and one `/data` connection. The default target for a bare port is `127.0.0.1`. Both `--stream-window-mib` and `--max-streams` are configurable on the device. Each receiving endpoint controls its own receive window.

## Open a preview

Sign in on the main AgentUse site, then open `/api/workspaces/<workspace_id>/devices/proxy` on that site. Each forward appears separately. For example, enabling both `web` and `docs` gives you two preview URLs with independent access grants for individual users or the entire namespace. Users with access open each preview from this page. If the origin server checks allowed hostnames, configure it to accept the preview hostname shown by the proxy.

Manually created preview settings are held in memory. Device page settings persist across Server restarts. When the device reconnects, its named forwards become available again. After a Server restart, the owner enables the preview again.

[Platform design and benchmark](../docs/platform/agentuse-proxy/readme.en.md)
