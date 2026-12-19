# Export service

Instance administrators can create a ZIP under **Settings → Platform → Data export**. It covers every workspace, including private resources. Closing the page leaves the job running. Return to see progress, download a completed archive or delete it. The default ZIP contains only JSON. Select **Include stored attachments** to add file contents.

## Reading the archive

```text
manifest.json
data/namespaces/000001.json
data/messages/000001.json
data/messages/000002.json
data/run_events/000001.json
data/file/000001.json
data/file_use/000001.json
files/default/<sha256>
```

Start with `manifest.json`. The format is `agentuse.export.v1`. Each entry in `tables` uses the logical table name without the `v2_` prefix and lists the row count in `rows` and ordered paths in `parts`. Each part is an independent UTF-8 JSON array of up to 10,000 rows. An empty table has one part containing `[]`. Join rows by keys. Part order does not guarantee chronological order.

This example reads messages one part at a time.

```python
import json
from zipfile import ZipFile

with ZipFile("export.zip") as archive:
    manifest = json.loads(archive.read("manifest.json"))
    table = manifest["tables"]["messages"]
    count = 0
    for part in table["parts"]:
        with archive.open(part) as stream:
            count += len(json.load(stream))
    assert count == table["rows"]
```

- Object keys match column names. Nulls, numbers, booleans and strings retain their types. JSON text remains a string and binary columns use Base64.
- `run_events` combines live rows and historical events restored by the [run service](../runService/readme.en.md). Internal event ZIPs are omitted from attachments.
- Both modes include `file` and `file_use`. When attachments are enabled, use `file_use.namespace` and the non-null `file_sha256` to locate `files/{namespace}/{sha256}`. Read names, paths, scopes and versions from `file_use`. Each workspace stores one copy per digest. This includes conversation files, assets, page source, custom harnesses and referenced historical versions.
- The [application table list](../../../server/internal/database/0001_baseline.go) and [file service](../fileService/readme.en.md) define the scope. External data sources, unrelated tables, locks, migration records, export jobs and prior ZIPs are excluded.
- `excluded_settings` and `excluded_columns` document exclusions for `server.security`, login and API token hashes, device setup tokens and key hashes, run token hashes and `providers.credentials`. Restoring authentication requires separate arrangements. **ZIPs are unencrypted.** Messages, logs and asset files can contain secrets. Restrict access and delete exports after use.

## Asynchronous jobs and consistency

The [export service](../../../server/internal/service/export/service.go) records the requester, options, status, phase, progress, timestamps, errors, row and file counts, ZIP size and SHA-256 in [server_exports](../../../server/internal/database/models/server_exports.go). A unique nullable `active_marker` allows one running job per database.

1. The API returns `202` and a `Location` immediately. The worker persists progress and a heartbeat once per second. The UI polls every two seconds while a job is running. `phase_current / phase_total` measures work within the current phase.
2. `tables` counts tables and `row_count` tracks rows written. File-backed SQLite uses a separate read-only WAL connection. MySQL and PostgreSQL use repeatable read. Rows, archive references and file references come from one snapshot. Rows stream into JSON. The worker spools references to a local temporary file and reads them back sequentially.
3. After the transaction closes, `archives` counts run archives restored and `attachments` tracks uncompressed bytes read. Missing objects, read errors or attachment size or SHA-256 mismatches fail the job.
4. `publishing` has no known total. Reserve local temporary space for the ZIP. The file service stores it at `exports/{id}.zip`. Only `completed` jobs allow downloads. Use `sha256` to verify the result.
5. Graceful shutdown cancels running jobs. After a crash, the next lookup or creation marks jobs with a heartbeat older than five minutes as `failed` and releases the slot. Healthy jobs have no fixed deadline. Start a new export after failure. Completed archives remain until an administrator deletes them.

## Instance API

All operations require an instance administrator. Workspace administration alone does not grant access.

| Request | Result |
| --- | --- |
| `POST /api/exports` | Submit `{"include_attachments":false}`. Returns `409` if another job is running |
| `GET /api/exports` | List jobs, newest first |
| `GET /api/exports/{id}` | Read status, phase, counts and checksum |
| `GET /api/exports/{id}/download` | Stream `application/zip`, or `409` if unavailable |
| `DELETE /api/exports/{id}` | Remove the finished job and ZIP, retaining original data. Returns `204` |

## Database major upgrades

The redacted format `agentuse.export.v1` records `database_major: 2` separately. Only the offline command `agentuse-server database export-v1` creates a migration archive with credentials. Stop all replicas, back up the database and file store, then use the v2 binary to export and run `agentuse-server database import-v2` before first startup. The target must use the same engine. Keep the original security key and blob paths. The ZIP contains secrets in plaintext. See the [migration guide](../../server/database.md#结构版本).
