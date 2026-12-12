## fileService · File service

A screenshot can appear under several paths, and a report at one path can change every day. The file service separates **stored bytes** from **where those bytes are used, and at which version**. SHA-256 identifies stored content within a workspace. Every business path has its own version sequence, so a message can keep opening the exact file that was sent.

### Storage abstraction

The Server uses local storage by default and can use Alibaba Cloud OSS. The [OSS adapter](../../../server/internal/service/file/oss.go) implements the existing [fileService storage interface](../../../server/internal/service/file/service.go). The existing [S3 backend](../../../server/internal/service/file/s3.go) remains available.

Backends store objects under workspace-specific prefixes such as `blobs/workspaces/<workspace_id>/sha256/3a/<sha256>`. The database records the physical location at publication. Local storage records an absolute filesystem path. OSS records `oss://<bucket>/<full-object-key>`, and S3 records `s3://<bucket>/<full-object-key>`. The full object key includes the configured prefix.

The Server checks that the recorded location matches the configured backend before reading or collecting an object. Moving existing files requires copying and verifying the objects and updating both the recorded locations and the Server configuration.

### Two tables

One [`file`](../../../server/internal/database/models/file.go) can have many [`file_use`](../../../server/internal/database/models/file_use.go) records in the same workspace.

| Table | Fields | Meaning |
| --- | --- | --- |
| `file` | `workspace_id`, `sha256` | Composite primary key. The Server computes the SHA-256 digest from the complete bytes. |
| `file` | `size_bytes` | Byte length used for read validation and quota accounting. |
| `file` | `storage_backend`, `storage_path` | Storage backend and absolute filesystem path or object URI. |
| `file_use` | `id` | Primary key identifying one specific path version. |
| `file_use` | `workspace_id`, `scope_kind`, `scope_id` | Business file tree, such as one conversation in one workspace. |
| `file_use` | `path`, `path_hash`, `version` | Canonical relative path, indexed path digest, and sequence starting at 1. |
| `file_use` | `workspace_id`, `file_sha256` | Composite foreign key to a file in the same workspace. Deletion markers have a null digest. |
| `file_use` | `filename`, `content_type` | Display name and media type for this revision. |
| `file_use` | `created_at`, `created_by` | Version creation time and actor. |

The path version is unique on `(workspace_id, scope_kind, scope_id, path_hash, version)`. Reads also compare the full `path`. The `(workspace_id, file_sha256)` index supports reference checks. Reuse the relative-path validation that keeps paths within their business file tree.

A version produced by a Run still belongs to the conversation file tree. The [Execution service](../runService/readme.en.md) records its `file_use.id` in `run_file_outputs`. The conversation API uses that link to derive output attribution.

### Paths, versions, and references

Within one conversation, A and B denote the digests of two different contents.

| Path | Version | Stored content |
| --- | --- | --- |
| `reports/result.md` | 1 | A |
| `reports/result.md` | 2 | B |
| `exports/result-copy.md` | 1 | A |

This workspace stores A and B once each. Another workspace that uploads A gets its own object. The file tree opens version 2 of `reports/result.md`. An earlier message that attached version 1 still opens A by its original `file_use.id`. When the [asset service](../assetService/readme.en.md) collects an attachment, it registers a version of those bytes in the asset scope and follows the source conversation's read permissions.

- **Write a path.** The first write creates version 1. Later writes append versions. Transactions and the unique constraint allocate versions under concurrency. A write with an expected version returns a conflict if the path has since changed.
- **Upload attachments.** A batch upload can allocate distinct paths for duplicate filenames. A write explicitly targeting the same logical path appends a version.
- **Delete a path.** Append a version with no content, which hides the path from the file tree. Recreating the path continues its version sequence. Messages can read referenced historical versions by ID for as long as those versions are retained.

### Reads, writes, and permissions

On write, stream the content to calculate its digest and size and check permissions and quota. Create or reuse the complete object by workspace and digest, then register `file` and `file_use` in one database transaction. Cleanup handles objects left by failed transactions. Publishing and reclaiming a digest share a cross-process lock. Cleanup checks references again while holding it. Quotas count the size of retained versions in each file tree.

On read, authorize the caller against the workspace and file tree before resolving the path or version ID and opening the object. Knowing a digest or an object key confers no access. Users retain their account permissions, and Clients use permissions granted for the current conversation or Run. Reclaim an object when its workspace releases all path versions and business references to it.

### Interfaces and adoption

| fileService operation | Input and result |
| --- | --- |
| [`PutUse`](../../../server/internal/service/file/uses.go#L96) | File tree, path, byte stream, and optional expected version. Returns the written `file_use`. |
| [`LinkUse`](../../../server/internal/service/file/uses.go#L137) | Append a revision in another scope for existing bytes in the same workspace |
| [`Resolve`](../../../server/internal/service/file/uses.go#L204) / [`OpenUse`](../../../server/internal/service/file/uses.go#L212) | Resolve a path at the latest or a specified version, or open content by its fixed version ID. |
| [`LivePaths`](../../../server/internal/service/file/uses.go#L242) / [`ListVersions`](../../../server/internal/service/file/uses.go#L250) | List visible paths or the historical versions of a path. |
| [`DeletePath`](../../../server/internal/service/file/uses.go#L258) | Remove a logical path and return its deletion version. |

Start with conversation attachments and conversation files. Identify a file tree by `scope_kind=conversation` and the conversation ID. Use the prefix `/apis/agentuse.net/v1/namespaces/{namespace}/conversations/{id}`.

- Upload with `POST /attachments`, list with `GET /attachments` and download a pinned version with `GET /attachments/{attachment_id}/content`.
- Read, write or delete a file by path with `GET`, `PUT` or `DELETE /files/{path...}`.

The conversation service authorizes both entry points before calling fileService. Messages pin attachment versions, and the file manager browses the latest paths.

The path endpoint accepts `GET ?version=N` to read a historical version. `PUT` and `DELETE` accept `?expected_version=N` and return the new version in `X-File-Version`. Listing attachments shows current paths. Filtering by `run_id` lists the output versions from that Run. Deleting an attachment by ID removes an unreferenced revision. Deleting by path hides the current file and retains pinned versions.

v4 initializes an empty database and a new file store. The Server checks for unreferenced blobs hourly. See [conversation files](../../server/conversation-files.md) and [storage configuration](../../server/cli.md).
