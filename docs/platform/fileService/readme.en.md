## fileService · File service

A screenshot can appear under several paths, and a report at one path can change every day. The file service separates **stored bytes** from **where those bytes are used, and at which version**. SHA-256 identifies stored content within a namespace. Every business path has its own version sequence, so a message can keep opening the exact file that was sent.

### Storage abstraction

The Server uses local storage by default and can use Alibaba Cloud OSS. The [OSS adapter](../../../server/internal/service/file/oss.go) implements the existing [fileService storage interface](../../../server/internal/service/file/service.go). The existing [S3 backend](../../../server/internal/service/file/s3.go) remains available.

Backends store objects under namespace-specific prefixes such as `blobs/workspaces/<workspace_id>/sha256/3a/<sha256>`. The database records the physical location at publication. Local storage records an absolute filesystem path. OSS records `oss://<bucket>/<full-object-key>`, and S3 records `s3://<bucket>/<full-object-key>`. The full object key includes the configured prefix.

The Server checks that the recorded location matches the configured backend before reading or collecting an object. Moving existing files requires copying and verifying the objects and updating both the recorded locations and the Server configuration.

### Two tables

One [`file`](../../../server/internal/database/models/file.go) can have many [`file_use`](../../../server/internal/database/models/file_use.go) records in the same namespace.

| Table | Fields | Meaning |
| --- | --- | --- |
| `file` | `workspace_id`, `sha256` | Composite primary key. The Server computes the SHA-256 digest from the complete bytes. |
| `file` | `size_bytes` | Byte length used for read validation and quota accounting. |
| `file` | `storage_backend`, `storage_path` | Storage backend and absolute filesystem path or object URI. |
| `file_use` | `id` | Primary key identifying one specific path version. |
| `file_use` | `workspace_id`, `scope_kind`, `scope_id` | Business file tree, such as one conversation in one namespace. |
| `file_use` | `path`, `path_hash`, `version` | Canonical relative path, indexed path digest, and sequence starting at 1. |
| `file_use` | `workspace_id`, `file_sha256` | Composite foreign key to a file in the same namespace. Deletion markers have a null digest. |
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

This namespace stores A and B once each. Another namespace that uploads A gets its own object. The file tree opens version 2 of `reports/result.md`. An earlier message that attached version 1 still opens A by its original `file_use.id`. When the [asset service](../assetService/readme.en.md) collects an attachment, it registers a version of those bytes in the asset scope and follows the source conversation's read permissions.

- **Write a path.** The first write creates version 1. Later writes append versions. Transactions and the unique constraint allocate versions under concurrency. A write with an expected version returns a conflict if the path has since changed.
- **Upload attachments.** A batch upload can allocate distinct paths for duplicate filenames. A write explicitly targeting the same logical path appends a version.
- **Delete a path.** Append a version with no content, which hides the path from the file tree. Recreating the path continues its version sequence. Messages can read referenced historical versions by ID for as long as those versions are retained.

### Reads, writes, and permissions

On write, stream the content to calculate its digest and size and check permissions and quota. Create or reuse the complete object by namespace and digest, then register `file` and `file_use` in one database transaction. Cleanup handles objects left by failed transactions. Publishing and reclaiming a digest share a cross-process lock. Cleanup checks references again while holding it. Quotas count the size of retained versions in each file tree.

On read, authorize the caller against the namespace and file tree before resolving the path or version ID and opening the object. Knowing a digest or an object key confers no access. Users retain their account permissions, and Clients use permissions granted for the current conversation or Run. Reclaim an object when its namespace releases all path versions and business references to it.

### Interfaces and adoption

| fileService operation | Input and result |
| --- | --- |
| [`PutUse`](../../../server/internal/service/file/uses.go#L96) | File tree, path, byte stream, and optional expected version. Returns the written `file_use`. |
| [`LinkUse`](../../../server/internal/service/file/uses.go#L137) | Append a revision in another scope for existing bytes in the same namespace |
| [`Resolve`](../../../server/internal/service/file/uses.go#L204) / [`OpenUse`](../../../server/internal/service/file/uses.go#L212) | Resolve the latest or a specific path revision, then open the content using its namespace ID and digest. |
| [`LivePaths`](../../../server/internal/service/file/uses.go#L246) / [`ListVersions`](../../../server/internal/service/file/uses.go#L254) | List visible paths or the historical versions of a path. |
| [`DeletePath`](../../../server/internal/service/file/uses.go#L262) | Remove a logical path and return its deletion version. |

Start with conversation attachments and conversation files. Identify a file tree by `scope_kind=conversation` and the conversation ID. Use the prefix `/apis/agentuse.net/v1/namespaces/{namespace}/conversations/{id}`.

- Upload with `POST /attachments`, list with `GET /attachments` and download a pinned version with `GET /attachments/{attachment_id}/content`.
- Read, write or delete a file by path with `GET`, `PUT` or `DELETE /files/{path...}`.

The conversation service authorizes both entry points before calling fileService. Messages pin attachment versions, and the file manager browses the latest paths.

The path endpoint accepts `GET ?version=N` to read a historical version. `PUT` and `DELETE` accept `?expected_version=N` and return the new version in `X-File-Version`. Listing attachments shows current paths. Filtering by `run_id` lists the output versions from that Run. Deleting an attachment by ID removes an unreferenced revision. Deleting by path hides the current file and retains pinned versions.

v4 initializes an empty database and a new file store. The Server checks for unreferenced blobs hourly. See [conversation files](../../server/conversation-files.md) and [storage configuration](../../server/cli.md).

### File previews

**Check preview support first, then request the part the user wants to see.** Opening an 80 MiB log loads the first 64 KiB. Scrolling fetches the next chunk. A ZIP opens to a directory listing. A PDF viewer requests the bytes needed for the selected page.

The [conversation file manager](../../../server/frontend/src/components/FileManager.tsx) and [asset version history](../../../server/frontend/src/pages/Assets.tsx) share a [preview component](../../../server/frontend/src/components/FilePreview.tsx). The [file service](../../../server/internal/service/file/preview.go) handles detection and partial reads for plain text, ZIP and PDF. Image previews retain the 16 MiB limit. Downloads remain available. Previews require no new tables, revisions or persistent copies.

#### Capability check and service methods

The conversation or asset service applies the same permissions as a download and passes an authorized, pinned revision to fileService. These signatures omit the common `ctx` and `db` parameters.

```go
type PreviewRef struct {
    Scope Scope  // namespace, scope kind and scope ID
    UseID string // file_use.id
}

type Previewer interface {
    CanPreview(ref PreviewRef) (PreviewInfo, error)
    PreviewText(ref PreviewRef, req TextRequest) (TextChunk, error)
    PreviewZIP(ref PreviewRef, req ZIPRequest) (ZIPPage, error)
    PreviewPDF(ref PreviewRef, req PDFRequest) (PDFChunk, error)
}
```

`CanPreview` returns a `PreviewInfo` for the authorized revision. Use `can_preview` to decide whether to show a preview and `kind` to select the method.

- A supported file returns `can_preview=true`, `size_bytes` and a `kind` of `text`, `zip` or `pdf`.
- An unavailable preview returns `can_preview=false` and a `reason` of `unsupported_type`, `invalid_format` or `limit_exceeded`. Both outcomes return HTTP `200`.
- Access failures, missing revisions and storage failures return an `error`.

Probe only the selected file. Listing a directory must not open every file. Treat the filename and `content_type` as hints since path writes may use `application/octet-stream`. Check up to the first 8 KiB for `%PDF-` and ZIP signatures, including empty archives. For ZIP, also check the end record and declared directory size. Otherwise accept UTF-8 text without NUL bytes, including empty text. Allow a character to straddle the sample boundary. A successful probe allows preview to start. Validate subsequent reads as well.

#### Type-specific reads

Offsets count bytes from the start of the original file, starting at zero. Each request covers one revision.

| Preview type | Request fields | Result fields |
| --- | --- | --- |
| Text | `offset`, `limit` | `offset`, `text`, `next_offset` |
| ZIP | `dir`, `cursor`, `limit` | `entries`, `next_cursor` |
| PDF | `offset`, `length` | `offset`, `length`, `size_bytes`, `body` |

- **`PreviewText`** Read up to `limit` bytes from `offset` (default 0). The default limit is 64 KiB, with a range of 4 bytes to 256 KiB. Start on a UTF-8 character boundary. If the chunk would end inside a character, stop before it and resume at the returned `next_offset`. The last chunk has a null `next_offset`. A read starting exactly at EOF returns an empty string. Stop on invalid encoding or NUL. Display code, JSON and HTML as escaped plain text.
- **`PreviewZIP`** List direct children of `dir` (default root). The page `limit` defaults to 100 and ranges from 1 to 200. Omit `cursor` on the first request. The last page has a null `next_cursor`. The [ZIP reader](../../../server/internal/service/file/preview_zip.go) checks the signature and reads metadata from the end record and central directory, synthesizing implied directories. Each entry has a `name` and a `kind` of `directory` or `file`. Files include `size_bytes` and `compressed_bytes`. Sort directories first, then by name within each group. Bind cursors to the revision and directory. Reset pagination when changing directories. List metadata only. Never extract entries, follow links or open nested archives. Reject traversal, absolute paths and duplicate normalized paths. Validate directory bounds before parsing and enforce limits while reading (8 MiB of directory data and 10,000 entries). The reader accepts single-volume archives with UTF-8 paths. Sizes or offsets requiring ZIP64 records fall back to download.
- **`PreviewPDF`** Read one continuous range at `offset` with a `length` of at most 1 MiB. Return the actual length, total file size and an `io.ReadCloser` body. The app loads the [PDF.js viewer](../../../server/frontend/src/components/PDFPreview.tsx) only when opening a PDF and initializes the range transport with `size_bytes`. The app bundles font resources and character maps. A jump to page 20 may require multiple ranges for cross-references, page contents and fonts. The browser resolves page numbers and renders pages on demand. Disable full-file prefetch, document scripts and external resource loading. Offer the original download if encryption or damage prevents rendering.

#### Business endpoints and examples

The two [preview endpoints](../../../server/internal/controller/file_preview.go) below are relative to `/apis/agentuse.net/v1/namespaces/{namespace}`. Use the appropriate one as `{ref}` in each example.

- For conversation files, message attachments and Run outputs, use `/conversations/{id}/attachments/{attachment_id}`. The file tree supplies the selected attachment ID. For path-based selection, use `Scope.Resolve` once and keep using that revision's ID.
- For assets, use `/assets/{id}/versions/{version}`. Apply the existing asset download policy, including source conversation access for collected files.

Call `CanPreview` with `GET {ref}/preview`. For JSON use `Accept: application/vnd.agentuse.dto+json`. The text `ab你好` takes 8 bytes. Only `ab你` fits within a 6-byte limit, so the next request starts at byte 5.

```http
GET {ref}/preview
200 {"can_preview":true,"kind":"text","size_bytes":8}

GET {ref}/preview/text?offset=0&limit=6
200 {"offset":0,"text":"ab你","next_offset":5}

GET {ref}/preview/text?offset=5&limit=6
200 {"offset":5,"text":"好","next_offset":null}
```

Continue a ZIP listing with the returned cursor in the same directory. PDF requests specify one inclusive `Range: bytes=start-end`. A reader requesting `[0, 65536)` sets the final byte to `65535`.

```http
GET {ref}/preview/zip?dir=src&limit=1
200 {"entries":[{"name":"lib","kind":"directory"}],"next_cursor":"c1"}

GET {ref}/preview/pdf
Range: bytes=0-65535

206 Partial Content
Content-Type: application/pdf
Accept-Ranges: bytes
Content-Range: bytes 0-65535/2097152
Content-Length: 65536
```

#### Guarantees and acceptance checks

1. **Revision and access.** Reauthorize every probe, page and range. Match both `Scope` and `file_use.id`, excluding deletion markers. Callers cannot supply a digest or storage location. A viewer pinned to v1 continues to read v1 after a path update. If access is revoked or the revision is removed, the next read returns the usual download error. Never switch to v2. Set `Cache-Control: private, no-store` and `X-Content-Type-Options: nosniff` on preview responses.
2. **Partial reads in storage.** The [Backend](../../../server/internal/service/file/service.go) method `GetRange(ctx, key, offset, length)` returns a stream for that range and the full object length. Reuse the location and total size checks from `OpenUse`. Use `ReaderAt` and `SectionReader` locally and native range requests for OSS and S3. Validate the returned range and total size. If the backend ignores the range, close the stream and fail. Never fetch the entire object to slice it. Close streams on cancellation and retain [access checks during streaming](../../../server/internal/controller/stream_access.go) for execution credentials.
3. **Failures and fallback.** Each method checks its own type and limits. Invalid parameters, cursor or type, and PDF requests without a single explicit range return `400`. Unsatisfiable PDF ranges return `416` with a `Content-Range` header such as `bytes */2097152`. Return `422` for invalid files or file limits discovered during a read. Keep the download action available when the caller still has access.
4. **Acceptance.** [HTTP tests](../../../server/internal/controller/file_preview_test.go) cover UTF-8 chunk boundaries, ZIP cursor isolation and PDF response ranges. [Read volume tests](../../../server/internal/service/file/preview_test.go) bound bytes read per operation. [Backend tests](../../../server/internal/service/file/range_test.go) verify local reads and simulated OSS and S3 responses, including ignored and incorrect ranges.
