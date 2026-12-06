## fileService · File service

A screenshot can appear under several paths, and a report at one path can change every day. The file service separates **stored bytes** from **where those bytes are used, and at which version**. SHA-256 identifies the stored content. Every business path has its own version sequence, so a message can keep opening the exact file that was sent.

### Storage abstraction

The Server uses local storage by default and can use Alibaba Cloud OSS. The [OSS adapter](../../../server/internal/service/file/oss.go) implements the existing [fileService storage interface](../../../server/internal/service/file/service.go). The existing [S3 backend](../../../server/internal/service/file/s3.go) remains available.

Every backend uses the same relative object key, such as `blobs/sha256/3a/<sha256>`. Local storage resolves the key under its configured directory. OSS resolves it under its configured bucket and prefix. The database supplies the business paths. To switch backends, copy the objects using the same keys, verify their contents, then switch the Server configuration.

### Two tables

One [`file`](../../../server/internal/database/models/file.go) can have many [`file_use`](../../../server/internal/database/models/file_use.go) records.

| Table | Fields | Meaning |
| --- | --- | --- |
| `file` | `sha256` | Primary key. The Server computes the 64-character lowercase hexadecimal digest from the complete bytes. |
| `file` | `storage_path` | Unique storage object key. The backend resolves it to its directory or bucket. |
| `file_use` | `id` | Primary key identifying one specific path version. |
| `file_use` | `workspace_id`, `scope_kind`, `scope_id` | Business file tree, such as one conversation in one workspace. |
| `file_use` | `path`, `path_hash`, `version` | Canonical relative path, indexed path digest, and sequence starting at 1. |
| `file_use` | `file_sha256` | Foreign key to `file.sha256`. A deletion entry has no file. Every other entry references existing content. |
| `file_use` | `filename`, `content_type`, `size_bytes` | Display, download, and quota metadata. |
| `file_use` | `created_at`, `created_by`, `source`, `device_id`, `run_id` | Version provenance. Device and Run fields apply where relevant. |

The path version is unique on `(workspace_id, scope_kind, scope_id, path_hash, version)`. Reads also compare the full `path`. Index `file_sha256` to find remaining references. Reuse the relative-path validation that keeps paths within their business file tree.

### Paths, versions, and references

Within one conversation, A and B denote the digests of two different contents.

| Path | Version | Stored content |
| --- | --- | --- |
| `reports/result.md` | 1 | A |
| `reports/result.md` | 2 | B |
| `exports/result-copy.md` | 1 | A |

Storage holds two objects, A and B. The file tree opens version 2 of `reports/result.md`. An earlier message that attached version 1 still opens A by its original `file_use.id`. A conversation artifact in Assets also pins a version and uses the source conversation's read permissions.

- **Write a path.** The first write creates version 1. Later writes append versions. Transactions and the unique constraint allocate versions under concurrency. A write with an expected version returns a conflict if the path has since changed.
- **Upload attachments.** A batch upload can allocate distinct paths for duplicate filenames. A write explicitly targeting the same logical path appends a version.
- **Delete a path.** Append a version with no content, which hides the path from the file tree. Recreating the path continues its version sequence. Messages can read referenced historical versions by ID for as long as those versions are retained.

### Reads, writes, and permissions

On write, stream the content to calculate its digest and size and check permissions and quota. Create the object by digest or reuse a complete object, then register `file` and `file_use` in one database transaction. Cleanup handles objects left by failed transactions. Publishing and reclaiming a digest share a cross-process lock. Cleanup checks references again while holding it. Quotas count the size of retained versions in each file tree.

On read, authorize the caller against the workspace and file tree before resolving the path or version ID and opening the object. Knowing a digest or an object key confers no access. Users retain their account permissions, and Clients use permissions granted for the current conversation or Run. Reclaim an object only after all path versions and business references to it are released.

### Interfaces and adoption

| fileService operation | Input and result |
| --- | --- |
| `PutUse` | File tree, path, byte stream, and optional expected version. Returns the written `file_use`. |
| `Resolve` / `OpenUse` | Resolve a path at the latest or a specified version, or open content by its fixed version ID. |
| `LivePaths` / `ListVersions` | List visible paths or the historical versions of a path. |
| `DeletePath` | Remove a logical path and return its deletion version. |

Start with conversation attachments and conversation files. Identify a file tree by `scope_kind=conversation` and the conversation ID. Keep `/conversations/{id}/attachments` for uploads, listing, and downloads by ID, and `/conversations/{id}/files/{path...}` for path-based reads and writes. The conversation service authorizes both entry points before calling fileService. Messages pin attachment versions, and the file manager browses the latest paths.

The path endpoint accepts `GET ?version=N` to read a historical version. `PUT` and `DELETE` accept `?expected_version=N` and return the new version in `X-File-Version`. Listing attachments shows current paths. Filtering by `run_id` lists the output versions from that Run. Deleting an attachment by ID removes an unreferenced revision. Deleting by path hides the current file and retains pinned versions.

v4 initializes an empty database and a new file store. The Server checks for unreferenced blobs hourly. See [conversation files](../../server/conversation-files.md) and [storage configuration](../../server/cli.md).
