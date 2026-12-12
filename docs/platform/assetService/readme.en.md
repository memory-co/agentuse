## assetService · Asset service

Assets have stable identities within a workspace. The [file service](../fileService/readme.en.md) stores content and versions for all four kinds. An Agent can bind several kinds at once.

### 1. Contents and execution

| Kind | Versioned content | Client behavior at session initialization |
| --- | --- | --- |
| `file` | Upload or collected conversation attachment | Verify size and SHA-256, save under `.agentuse-assets/<asset ID>/<version>/<filename>` in the shared conversation workspace and add the relative path to the instructions |
| `skill` | ZIP with a root `SKILL.md` that supplies the name and description | Verify, extract and pass via `--skills-dir`. Keep the skill name unchanged across versions |
| `database` | JSON with driver, host, port and database | Check pinned metadata. No database connection is opened |
| `repository` | JSON with an HTTPS or SSH repository URL and optional Git ref | Check pinned metadata. No checkout is performed |

External descriptors are limited to 64 KiB. They contain configuration only, excluding data snapshots and Git objects. Use `credential_ref` for credentials. Credential resolution is deferred. [Examples](../../server/assets/use/readme.en.md) · [Validation](../../../server/internal/service/asset/content.go) · [Client initialization](../../../client/internal/service/run/resources.go)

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

Direct file uploads default to workspace visibility. Other kinds default to private. Collected assets follow source conversation permissions. Owners and workspace administrators can publish and delete. Review private files and skills before sharing an Agent since its execution environment receives them.

Deleting an asset or its source conversation retires the corresponding assets. They disappear from ordinary queries and new bindings. File history remains available through [execution credentials](../../../server/internal/service/run/resources.go) scoped to the workspace, Agent version, asset ID and version number.

### 4. API and upgrades

The list accepts grouped `filters` for kind, owner and visibility. For collected files the effective visibility filter is `conversation`. [Saved views](../viewService/readme.en.md)

Prefix paths with `/apis/agentuse.net/v1/namespaces/{namespace}`. Uploads use the multipart `file` field and respect `attachment-max-bytes`.

For the business API in this table, send `Accept: application/vnd.agentuse.dto+json`. For kubectl resource names and fields, see the [cloud-native control plane](../cloudNativeControlPlane/readme.en.md).

| Operation | Method and path |
| --- | --- |
| List, read, retire | `GET /assets`, `GET /assets/{id}`, `DELETE /assets/{id}` |
| Create | `POST /assets/upload` with optional `kind`, `name`, `description`, `visibility` |
| Collect | `POST /assets` with `kind=file`, `conversation_id`, `attachment_id` and optional `name` |
| List versions, publish | `GET /assets/{id}/versions`, `POST /assets/{id}/versions` with `base_version` |
| Read or download a version | `GET /assets/{id}/versions/{version}`, `GET /assets/{id}/versions/{version}/content` |
| [Preview a version](../fileService/readme.en.md#file-previews) | Check `GET /assets/{id}/versions/{version}/preview`, then request `/preview/text`, `/preview/zip` or `/preview/pdf` as needed |

**Upgrade Server and Client together.** Back up the database and file store first. Use a fresh database or migrate the schema and data manually. There is no automatic conversion of skill tables or bindings. Republish assets and configure Agents when starting fresh.
