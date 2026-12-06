## assetService · Asset service

A report can start as a conversation attachment and later become an asset with its own name and version history. A direct upload also creates an asset. The asset service manages identity, provenance, and access in the workspace. The [file service](../fileService/readme.en.md) stores bytes and versions.

### Assets and versions

Creation writes version 1 at `(workspace_id, 'asset', asset_id, 'content')`. Publishing uses the same logical path even when the filename changes. The request includes `base_version`. A concurrent publication returns 409, and existing download links continue to identify their original bytes.

When collecting an attachment, the Server checks access to that exact revision, then creates an asset-scoped `file_use`. Both records share the stored object within the workspace. A later change or deletion of the source path leaves the collected version available. Uploads, publications, and downloads use the configured local, OSS, or S3 file backend.

### Database tables

| Table | Relationship | Responsibility |
| --- | --- | --- |
| [`asset`](../../../server/internal/database/models/asset.go) | Primary key `id`, scoped by `workspace_id` | Name, owner, kind, timestamps, and optional source conversation and attachment IDs |
| [`file_use`](../../../server/internal/database/models/file_use.go) | `scope_kind='asset'` and `scope_id=asset.id` | Filename, version number, digest, and publisher of each revision. The highest version is current |
| [`file`](../../../server/internal/database/models/file.go) | `(workspace_id, sha256)` | Object location and byte count. Identical content is deduplicated within a workspace |

### Permissions and lifecycle

Workspace members can read directly uploaded assets. A collected asset and its subsequent versions follow the source conversation's read permissions. The owner and workspace administrators can publish and delete. Deleting an asset releases all its versions and leaves its source attachment available. Collection pins the source attachment revision. Deleting the source conversation removes assets collected from it. The file service reclaims objects after all references are released.

Existing collected artifacts keep their IDs when moved to this version model. Skills continue to use their existing service pending a separate migration.

### API

Prepend `/api/workspaces/{workspace_id}` to the paths below. Upload and publication accept a multipart `file` field and use the Server's `attachment-max-bytes` limit.

| Action | Method and path |
| --- | --- |
| List or read assets | `GET /assets`, `GET /assets/{id}` |
| Create from an upload | `POST /assets/upload`, optional `name` |
| Collect a conversation attachment | `POST /assets` with `kind=artifact`, `conversation_id`, `attachment_id`, and optional `name` |
| List versions | `GET /assets/{id}/versions` |
| Publish a version | `POST /assets/{id}/versions`, also include `base_version` |
| Download a fixed version | `GET /assets/{id}/versions/{version}/content` |
| Delete an asset | `DELETE /assets/{id}` |

[Using Assets](../../server/assets/use/readme.en.md) · [Conversation service](../conversationService/readme.en.md)
