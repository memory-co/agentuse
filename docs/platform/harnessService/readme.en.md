## harnessService · Harness service

Built-in harnesses ship with the Client. The Harness service handles uploads, version selection, and device delivery for custom workspace packages.

[![Built-in harnesses ship with the Client. Workspaces upload custom archives and distribute them through the File service. New conversations use the selected release. Existing sessions resume with their cached revision.](./distribution.en.svg)](./distribution.en.svg)

### 1. Built-in harnesses

The build embeds ZIP archives for Codex, Claude Code, AGY, and Pi in the Client binary. At startup, the Client extracts its built-in packages and probes their entry points and native CLI dependencies. Devices report harness names and availability. The Client binary determines the built-in versions. The Server's package catalog and File service accept custom workspace packages.

After a Client upgrade, new sessions use its current built-in package. Existing sessions resume with their local revision. The Client retains cached packages for those sessions. Devices manage native CLIs and sign-in credentials locally. [Built-in loading](../../../client/internal/service/harness/builtin.go) · [harnessctl protocol](../harnessctl/readme.en.md)

### 2. Custom workspace harnesses

1. A workspace administrator uploads a ZIP from **Settings → Harnesses**. The service validates the manifest, entry point, supported platforms, and archive layout. Each ZIP can be up to 4 MiB. **Names are unique across the Server instance**, enforced by a unique index on the name. If workspace A registers `abc`, an upload named `abc` in workspace B returns HTTP 409. Built-in names and aliases such as `claude` and `claudecode` are reserved.
2. A harness, its history, and its selection belong to the workspace that uploaded it. Each release pins an immutable ZIP in the File service under a logical path such as `harness/abc/1.2.0.zip`. Retrying an upload with the same bytes reuses the release. Different bytes for the same version cause a conflict. Each upload, including the first, enters the catalog. An administrator clicks **Select and sync** to set the workspace default. [File service](../fileService/readme.en.md)
3. The Server includes the workspace selection in the first heartbeat acknowledgement after connection. When an administrator selects a version, rolls back or clicks **Sync again**, the next heartbeat acknowledgement carries the latest selection for devices in that workspace. Offline devices catch up on reconnect. The Client never polls the catalog. Regular heartbeats skip the catalog query. Only a cache miss opens a short-lived WebSocket to download packages. The Client checks SHA-256, size, and archive layout before installing atomically. It derives a cache key from the authenticated Server ID, workspace, and harness ID, with each package addressed by revision. One Client can use separate packages named `abc` from two Servers. [Client synchronization](../../../client/internal/service/run/harness_packages.go)
4. An administrator can select a historical release. New sessions use it after devices report they have verified the package and its dependencies. Existing sessions keep the cache key and revision they started with. A failed sync leaves the device online. Settings shows the version it actually reports. For offline development, import an explicit ZIP with `agentuse harness list --install ./adapter.zip`. [Device service](../clientService/readme.en.md)

### 3. Database and interfaces

| Record | Key fields | Responsibility |
| --- | --- | --- |
| [`harnesses`](../../../server/internal/database/models/harnesses.go) | `id`, `namespace`, `name`, `default_version_id` | Owning workspace, globally unique name, and selected release |
| [`harness_versions`](../../../server/internal/database/models/harnesses.go) | `id`, `harness_id`, `version`, `revision`, `file_use_id` | Metadata and immutable archive reference for a custom release |
| [`node_harnesses`](../../../server/internal/database/models/device_harnesses.go) | `device_id`, `harness`, `available`, `id` | Device detection and the installation permission key. Custom harnesses also record their installed version and `harness_revision` |

Browser requests use the `/apis/agentuse.net/v1/namespaces/{namespace}` prefix.

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/harnesses/catalog` | Workspace custom catalog, history, and selection |
| POST | `/harnesses/catalog` | Administrator upload using the multipart field `file` |
| PUT | `/harnesses/catalog/{id}/selection` | Administrator selects, rolls back or retries a release using `version_id` |
| GET | `/harnesses/versions/{version_id}/archive` | Workspace member downloads an immutable ZIP |

Devices read `harness_packages` from the heartbeat acknowledgement and use the `download` operation in `harness_package` messages for missing archives. Standard device heartbeats report availability for built-in and custom harnesses. [Server API](../../server/api.md)

### 4. Rollout

Upgrade the Server first, then the Client. Existing selections persist. Older Clients keep polling until upgraded.

[Agent service](../agentService/readme.en.md) · [Execution service](../runService/readme.en.md) · [harnessctl](../harnessctl/readme.en.md)
