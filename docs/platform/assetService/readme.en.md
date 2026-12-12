## assetService · Asset service

Assets have stable identities within a workspace. The [file service](../fileService/readme.en.md) stores content and versions for all five kinds. An Agent can bind several kinds at once.

### 1. Contents and execution

| Kind | Versioned content | Client behavior at session initialization |
| --- | --- | --- |
| `file` | Upload or collected conversation attachment | Verify size and SHA-256, save under `.agentuse-assets/<asset ID>/<version>/<filename>` in the shared conversation workspace and add the relative path to the instructions |
| `skill` | ZIP with a root `SKILL.md` that supplies the name and description | Verify, extract and pass via `--skills-dir`. Keep the skill name unchanged across versions |
| `database` | JSON with driver, host, port and database | Add the code to Agent instructions. The server runs SQL in read-only transactions |
| `timeseries` | Built-in AgentUse or remote Prometheus descriptor | Add the pinned source code to instructions. The server handles PromQL |
| `repository` | JSON with an HTTPS or SSH repository URL and optional Git ref | Check pinned metadata. No checkout is performed |

External descriptors are limited to 64 KiB. They contain configuration only, excluding data snapshots and Git objects. Use `credential_ref` for credentials. The server resolves approved credentials at query time. [Examples](../../server/assets/use/readme.en.md) · [Validation](../../../server/internal/service/asset/content.go) · [Client initialization](../../../client/internal/service/run/resources.go)

### 2. Storage and versions

| Table | Responsibility |
| --- | --- |
| [`asset`](../../../server/internal/database/models/asset.go) | Workspace, kind, name, description, owner, visibility, source and deletion time |
| [`file_use`](../../../server/internal/database/models/file_use.go) | Filename, digest and publisher for each version at `(workspace_id, 'asset', asset_id, 'content')`. The highest version is current |
| [`file`](../../../server/internal/database/models/file.go) | Size and physical location, deduplicated by workspace and SHA-256 |
| [`agent_assets`](../../../server/internal/database/models/agent_assets.go) | Primary key `(agent_version_id, asset_id)`, pinned number `asset_version` and load order `position` |

Publication starts at v1. Collection creates a reference to the same bytes, independent of later changes to the original attachment. Subsequent uploads must match the original kind and supply the current `base_version`. Stale requests return 409.

The [Agent service](../agentService/readme.en.md) checks the owner's access at publication. Each Agent version supports up to 64 distinct asset IDs with case-insensitively unique skill names. Publishing v2 leaves existing v1 bindings intact. Publish a new Agent version to change pins.

### 3. Access and deletion

Direct file uploads default to workspace visibility. Other kinds default to private. Collected assets follow source conversation permissions. [Resource permissions](../permissionService/readme.en.md) separate metadata, content access and publishing. Only owners and namespace administrators can manage sharing and delete assets. Review private files and skills before sharing an Agent since its execution environment receives them.

Deleting an asset or its source conversation retires the corresponding assets. They disappear from ordinary queries and new bindings. File history remains available through [execution credentials](../../../server/internal/service/run/resources.go) scoped to the workspace, Agent version, asset ID and version number.

### 4. API and upgrades

The list accepts grouped `filters` for kind, owner and visibility. For collected files the effective visibility filter is `conversation`. [Saved views](../viewService/readme.en.md)

Prefix paths with `/apis/agentuse.net/v1/namespaces/{namespace}`. Uploads use the multipart `file` field and respect `attachment-max-bytes`.

For the business API in this table, send `Accept: application/vnd.agentuse.dto+json`. For kubectl resource names and fields, see the [cloud-native control plane](../cloudNativeControlPlane/readme.en.md).

| Operation | Method and path |
| --- | --- |
| List, read, retire | `GET /assets`, `GET /assets/{id}`, `DELETE /assets/{id}` |
| Create | `POST /assets/upload` with optional `kind`, `name`, `description`, `access` |
| Manage sharing | `GET /assets/{id}/access` and `PUT /assets/{id}/access` |
| Collect | `POST /assets` with `kind=file`, `conversation_id`, `attachment_id` and optional `name` |
| List versions, publish | `GET /assets/{id}/versions`, `POST /assets/{id}/versions` with `base_version` |
| Read or download a version | `GET /assets/{id}/versions/{version}`, `GET /assets/{id}/versions/{version}/content` |
| [Preview a version](../fileService/readme.en.md#file-previews) | Check `GET /assets/{id}/versions/{version}/preview`, then request `/preview/text`, `/preview/zip` or `/preview/pdf` as needed |

**Upgrade.** Back up the database and file store. Deployments already using unified assets receive data source codes and page tables through migrations 0027 and 0028. Legacy skill tables and bindings still require manual migration. Upgrade the Client to use the page commands.

### 5. Data source access

Database and time series codes are unique per workspace and default to the asset ID, including migrated databases. Each workspace gets an immutable `agentuse` source containing only `{"driver":"agentuse"}`. [metricService](../metricService/readme.en.md) limits results to devices visible to the viewer.

Verify external destinations, read-only users and query templates. Copy the asset ID and version SHA-256 from asset details, configure `asset_access` in the Server’s private `settings.yaml` and restart. Keep credentials out of descriptors.

```yaml
asset_access:
  "<asset-id>":
    sha256: "<descriptor-sha256>"
    credential_ref: metrics-reader
    secret: "<bearer-token>"
    queries:
      - up
  "<database-asset-id>":
    sha256: "<database-descriptor-sha256>"
    credential_ref: db-reader
    secret: "<database-password>"
    queries:
      - 'SELECT created_at, amount FROM orders WHERE $__timeFilter(created_at) AND region=$region'
```

The [query service](../../../server/internal/service/asset/query.go) verifies live access, version, digest and credential reference. Only one digest per external asset is authorized at a time. Rebind older pages after changing the grant. TLS verification is on by default. Prometheus redirects are rejected. Use `allow_insecure: true` only in isolated tests, as it permits HTTP and disables SQL TLS.

- Administrators can `POST /assets/{id}/test` and try new templates via `POST /assets/{id}/query`. Supply `version`, `query` and optional `params` or `from/to/step` in seconds. Regular previews and [pages](../pageService/readme.en.md) require exact external query templates. Logs record the digest, viewer, version, duration and success.
- PostgreSQL and MySQL use [bound parameters and read-only transactions](../../../server/internal/service/asset/sql.go). Grant SELECT only. Use one SELECT without comments or semicolons. Supported macros include `$__timeFilter(column)`, `$__timeFrom()` and `$__timeTo()`. Leave values such as `$region` unquoted. Limit 10,000 rows and 128 columns.
- Prometheus uses `/api/v1/query` and `/api/v1/query_range`. Limit 1,000 series and 50,000 samples. The query budget is 15 seconds and eight concurrent requests. Results use columnar DataFrames with names, labels, types and values. HTTP API sources are a TODO.
