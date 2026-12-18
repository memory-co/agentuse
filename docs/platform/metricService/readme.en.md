# metricService · Metric service

> The [node proposal](../nodeService/readme.en.md) identifies hosts and workloads by node UID. Deduplicate identical samples across Client connections and avoid adding child usage to inclusive host totals. The current implementation follows.

The metric service stores time series from business services. The same PromQL expressions and response format work with the AgentUse database and compatible external stores.

## Data flow

1. The [Client](../../../client/internal/service/run/device_metrics.go) samples the host every 10 seconds. All connections share one sample. [Hub](../../../server/internal/hub/metrics.go) records the sample after an authenticated heartbeat succeeds. Repeated snapshots with the same timestamp only update connection and active run metrics. The device list still reads the latest snapshot from `devices.metrics`.
2. The [writer](../../../server/internal/service/metric/service.go) adds the namespace, copies labels and queues batches in memory. It flushes once a second or at 512 samples, grouping points by series and timestamp. Each write gets three attempts of up to three seconds. Full queues and failed batches cause logged gaps. Shutdown allows up to 10 seconds to drain the queue. A crash can lose buffered samples.
3. The [query layer](../../../server/internal/service/metric/query.go) uses the official Prometheus `promql.Engine` and `storage.Queryable`. Each backend supplies raw points. AgentUse checks visibility before evaluating functions and aggregations.

## Storage configuration

Use [settings](../settingService/readme.en.md) in `~/.agentuse/settings.yaml`. Flags override environment variables and file settings. Restart the Server to switch stores. Switching does not migrate history. Remote failures do not trigger local fallback.

### Default database

```yaml
metric:
  driver: database
  retention: 7d
```

[Migration 0001](../../../server/internal/database/0001_baseline.go) creates `metric_series` and `metric_samples` on SQLite, MySQL and PostgreSQL. The [SQL adapter](../../../server/internal/service/metric/database.go) hashes the canonical labels including name and namespace with SHA-256 and caches series IDs. Samples use a composite key of series ID and timestamp in milliseconds. The first value wins on duplicates. Cleanup runs every minute in batches. At 11 metrics per device every 10 seconds, 100 devices generate about 9.5 million points per day. Consider an external store for this volume.

### Prometheus

Enable `--web.enable-remote-write-receiver` on Prometheus. Limit access to trusted networks. AgentUse uses Snappy-compressed Remote Write 1.0 and sample-based Remote Read.

```yaml
metric:
  driver: prometheus
  remote_write_url: http://prometheus:9090/api/v1/write
  remote_read_url: http://prometheus:9090/api/v1/read
```

### Compatible time-series databases

For a single-node VictoriaMetrics deployment, specify the query service root. This mode requires range vector selectors submitted to `/api/v1/query` to return raw timestamps in a matrix.

```yaml
metric:
  driver: remote
  remote_write_url: http://victoriametrics:8428/api/v1/write
  query_url: http://victoriametrics:8428
```

Both remote drivers need one write URL and exactly one read method. Prefer Remote Read. The remote store controls retention. Set `metric.tenant` for `X-Scope-OrgID` and `AGENTUSE_METRIC_TOKEN` for bearer authentication. Use HTTPS across networks. The [remote adapter](../../../server/internal/service/metric/remote.go) partitions series by `agentuse_server` using the Server CA fingerprint. Replacing the CA changes this ID.

Other options use `AGENTUSE_METRIC_` plus the uppercase key or `--metric-` plus the hyphenated key, for example `AGENTUSE_METRIC_REMOTE_WRITE_URL` and `--metric-remote-write-url`.

## Device metrics

Each series carries `namespace` and the original `device_id`. Client timestamps apply to host measurements. The Server timestamps connection state and active runs.

| Name after `agentuse_device_` | Meaning |
| --- | --- |
| `online`, `active_runs` | Heartbeats report 1 and the active run count. A detected disconnect records zero for both. |
| `load1`, `load5`, `load15` | OS load averages over 1, 5 and 15 minutes |
| `cpu_used_cores`, `cpu_total_cores` | Used and total logical cores |
| `memory_used_bytes`, `memory_total_bytes` | Used and total physical memory |
| `disk_used_bytes`, `disk_total_bytes` | Used space and capacity of the session filesystem |

Device charts cover 1, 6 or 24 hours or 7 days. Each percentage divides average usage by average capacity in the same bucket. Missing buckets leave gaps. Reset clears the latest snapshot. History persists until expiry. Deleted devices are excluded from queries.

## Query API

[Endpoints](../../../server/internal/controller/metrics.go) accept GET parameters or POST forms under `/apis/agentuse.net/v1/namespaces/{namespace}/metrics`. Authenticate with a user token or session. Every selector is limited to the current namespace and visible devices. Only owners and workspace admins can query private devices. Protect external storage credentials separately.

- `/query` takes `query` and optional `time`, defaulting to now.
- `/query_range` takes `query`, `start`, `end` and `step`. Supply Unix seconds or RFC3339 timestamps. Steps accept seconds or durations such as `30s`.

Responses use `status`, `data.resultType` and `data.result`. Limits are 31 days, 11,000 evaluation points per series, 1 million samples, four concurrent queries and a ten-second timeout. Instant vectors use a five-minute lookback. For current connectivity use the device list.

```promql
100 * avg_over_time(agentuse_device_cpu_used_cores[5m]) / avg_over_time(agentuse_device_cpu_total_cores[5m])
```

## Adding producers

Call `MetricService.Record(ctx, samples...)` with a namespace-bound context or periodically [Gather](../../../server/internal/service/metric/registry.go) a per-namespace Prometheus registry. Producers own the sampling interval and cumulative values. Gauge, Counter and classic Histogram are supported. The built-in producer is the device heartbeat.

Use the `agentuse_` prefix, up to 256 samples per call and 16 labels per sample. The service owns `namespace` and `agentuse_server`. Series with `device_id` follow device visibility. Other series are namespace-wide. Add access checks before collecting other private resources. Avoid high-cardinality labels such as run or conversation IDs, user input, URLs and secrets.

The built-in `agentuse` asset queries this service with the viewer’s device scope. See [pageService](../pageService/readme.en.md).
