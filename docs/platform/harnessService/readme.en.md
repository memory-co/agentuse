## harnessService · Harness service

AgentUse Server publishes harness packages, selects versions, and distributes archives. After connecting, the Client downloads and installs a version, then reports the installed version and probe results to the Device service. **Settings → Harnesses** shows built-in and custom workspace packages together with their version history.

A package contains `manifest.json`, the `harnessctl` entry point, and adapter code. Devices supply their native CLI and credentials for Codex, Claude Code, Pi, and other backends. Commands and events follow the [harnessctl protocol](../harnessctl/readme.en.md).

### 1. From release to device

[![Server startup imports built-in packages and workspace administrators upload custom packages. The Harness service registers versions and delegates archive storage to the File service. A registered device authenticates, downloads, verifies, installs, and reports its actual version. Rollback affects new conversations. Existing sessions keep their pinned revisions.](./distribution.en.svg)](./distribution.en.svg)

1. **Build and import.** The Server binary embeds deterministic ZIP archives. Once its database and File service are ready, startup validates each manifest and archive digest, then imports missing built-in releases. The packaging script builds standalone `.tar.gz` releases and Server distribution ZIPs. Earlier releases can be imported from published archives before rollout. [Packaging script](../../../harnessctl/package.py)
2. **Register and store.** A workspace administrator uploads a custom ZIP. The service validates its name, version, protocol, platform, entry point, and archive layout. The File service stores the complete archive, and the release references an immutable `file_use.id`. Each Server instance stores one copy of the built-in catalog. Custom packages belong to the workspace that uploaded them.
3. **Authenticate and download.** The Client binary ships without built-in adapter packages. The Client authenticates with its device credentials. The Server derives the workspace from that device identity and provides the available versions and download authorization. The manifest lists the package version, platform, size, and SHA-256. Catalog reads and downloads use a short-lived device-authenticated WebSocket. The Server authorizes each package using the device workspace. Interrupted downloads can be retried.
4. **Install and report.** The Client verifies archive size and SHA-256, checks archive paths and the manifest in a staging directory, and installs atomically into a local cache keyed by `revision`. It probes the entry point and native CLI dependencies before reporting the version, `harness_revision`, and availability. A failed install leaves the device online and existing sessions can continue using their cached version. New dispatches depend on a successful probe of the selected release. [Device service](../deviceService/readme.en.md)

Both upload and install enforce safe extraction paths, a valid entry point, and an uncompressed size limit. Custom packages run on devices. Existing workspace and device permissions govern installation. Each connection to a Server and workspace has its own authorization and version selection. The local cache can reuse identical verified content.

### 2. Catalog, versions, and storage

| Record | Key fields | Responsibility |
| --- | --- | --- |
| Harness catalog `harnesses` | `id`, `scope_id`, `name`, `default_version_id` | Distinguishes the built-in catalog from workspace packages. Stable IDs preserve scope and source when names overlap |
| Release `harness_versions` | `id`, `harness_id`, release version, manifest, `file_use_id` | Records protocol and platform requirements and pins one immutable archive |
| Workspace version selection `workspace_harnesses` | `workspace_id`, `name`, `version_id` | Chooses the version for new conversations in the workspace |
| Device probe `device_harnesses` | `device_id`, harness, `harness_revision`, availability | Records what the device actually reports |

Each release has a logical path such as `harness/codex/0.4.4.zip`. The File service stores relative paths and can identify a file tree with `scope_kind=harness` and the harness ID. Built-in packages live in a dedicated instance scope with access controlled by the Harness service. Custom packages use workspace isolation and a 4 MiB upload limit per archive. The File service resolves physical storage to a persistent local volume, OSS, or S3. [File service](../fileService/readme.en.md)

Each harness release has one immutable ZIP. Its manifest declares the supported platforms. Startup import reuses matching SHA-256 records and reports conflicts while preserving the original release. Import is safe to retry concurrently. The service writes version selection during initial configuration and explicit changes. Releases available for rollback or still referenced by a session retain their `file_use` references. Back up both the database and the storage backend. A fresh volume can be seeded from releases embedded in the current Server binary. Older releases and custom uploads depend on the original storage or its backup.

The manifest version labels the release, the archive SHA-256 verifies the download, and the device's `harness_revision` identifies the adapter content pinned to a local session. [Client revision calculation](../../../client/internal/service/harness/service.go#L62)

### 3. Selection, rollback, and offline use

Settings shows the **selected version** and the **version reported by each device**. To roll back, an administrator selects a retained release. After the Client synchronizes, verifies, and reports it, new conversations can use that version. Active sessions and sessions that need to resume keep their pinned `revision`. The native CLI still needs to satisfy the archived package's dependencies. The Client already looks up past installations by revision during recovery. [Client recovery](../../../client/internal/service/harness/recovery.go#L38)

For connected execution, the authenticated Server and workspace authorize versions. Offline execution uses previously downloaded packages or packages imported with `agentuse harnesses --install ./adapter.zip` for standalone development without registration. A new Client needs an initial sync or manual import before it can run a harness. [Standalone development entry point](../../../client/internal/service/harness/managed.go)

### 4. Interfaces

Read the catalog at `/api/workspaces/{workspace_id}/harnesses/catalog`. Workspace administrators upload the multipart field `file` to the same path and select a release with `PUT /harnesses/catalog/{id}/selection` and a `version_id` body. Workspace members can download an immutable release with `GET /harnesses/versions/{version_id}/archive`. Use the workspace prefix for both relative paths.

Devices use `harness_package` messages to list selected versions and download archives. The workspace comes from authenticated device identity. Clients synchronize periodically after connecting while the execution connection continues to carry messages and results. [Server API](../../server/api.md)

### 5. Rollout

1. Release the Server first with built-in import, history, custom uploads, and authorized device downloads. Check that expected historical releases are available and file storage persists.
2. Release the Client without built-in adapters. Verify that a device with an empty cache connects, downloads, installs, probes, and reports a package. Retain cached revisions used by existing sessions.
3. Use the device report to confirm version changes in Settings, with controls for downloading, selecting, and rolling back historical releases. Verify that new conversations follow the selection and existing sessions resume with their original revision.

[Agent service](../agentService/readme.en.md) · [Execution service](../runService/readme.en.md) · [harnessctl protocol](../harnessctl/readme.en.md)
