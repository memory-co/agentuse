## settingService · Configuration service

The configuration service loads deployment options and database-backed settings for the Server. It resolves the database connection first, then loads the instance settings that persist through restarts, releases, and Pod replacements.

### 1. Before connecting to the database

For options available from multiple sources, precedence is **CLI flags → environment variables → `~/.agentuse/settings.yaml` → defaults**. The local file accepts `addr`, `public_url`, `database.driver`, `database.dsn`, and transport policy. For MySQL and PostgreSQL, inject the settings encryption key as `AGENTUSE_SECURITY_KEY` from a deployment Secret. Environment and flag overrides apply to the current process.

```yaml
addr: ":8080"
public_url: https://agentuse.example.com
database:
  driver: sqlite
  dsn: /data/agentuse.db
security:
  preview:
    sandbox: false
    no_referrer: false
  ws_encryption: true
  prepare_timeout: 30m
  run_timeout: 24h
```

[Startup implementation](../../../server/internal/service/setting/startup.go) · [CLI flags and environment variables](../../server/cli.md)

### 2. After connecting to the database

| Table | Primary key | Value |
| --- | --- | --- |
| [`settings`](../../../server/internal/database/models/settings.go) | `setting_key`, scoped to the Server instance | One complete binary value per key. The configuration service decodes each setting. |

The `server.security` key holds one versioned record with the CA and private key, the transport certificate and private key, and the execution ticket and browser JWT signing keys. Initialization, legacy import, and certificate renewal read and replace the record under a database lock. The security package validates the material and renews the certificate. The configuration service persists the record.

SQLite stores this record in its database file by default and supports encryption if a key is configured before the first write. MySQL and PostgreSQL use AES-256-GCM. A replacement Pod loads the original CA and signing keys from the same database and uses the same encryption key. The device service manages individual device certificate records and revocations.

The process loads the configuration at startup. Internal callers use typed methods, and the design docs describe the configuration structure. [Security setting implementation](../../../server/internal/service/setting/security.go) · [Device service](../deviceService/readme.en.md)

### 3. Initialization and recovery

`0001_resource_inbox` creates `settings` directly. Start with an empty database. Server stores the security record under `server.security`. If you import the CA and signing keys from local files, check the `ServerID` in the startup log. Keep the old database and keys backed up and register devices in the new database.

[Migration implementation](../../../server/internal/database/0001_baseline.go) · [Backup and recovery](../../server/database.md#服务端安全身份)

At startup, `asset_access` in local `settings.yaml` maps asset IDs to descriptor digests, query templates and secrets. See [assetService](../assetService/readme.en.md).
