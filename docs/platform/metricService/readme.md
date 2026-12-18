# metricService · 指标服务

> 按[节点服务草案](../nodeService/readme.md)，主机和工作负载按节点 UID 区分。同一采样不因多个 Client 连接重复计入，父节点汇总不与子节点用量直接相加。下文说明当前实现。

指标服务为各业务服务保存带时间戳的数值，并通过统一的 PromQL 接口提供即时查询和历史曲线。默认使用 AgentUse 当前数据库。切换到远端时，前端查询语句和返回结构保持一致。

## 数据链路

1. [Client 采样](../../../client/internal/service/run/device_metrics.go)每 10 秒生成一次设备快照，多个连接共用。心跳还会在容量变化时发送。
2. [Hub](../../../server/internal/hub/metrics.go)在认证和设备状态更新成功后，将心跳转换为样本。设备列表继续读取 `devices.metrics` 最新快照。连续心跳携带相同采样时间时，只记录新的连接状态和运行数。
3. [指标服务](../../../server/internal/service/metric/service.go)复制标签并补入所属工作区，写入有界内存队列。后台按序列合并，每秒或累计 512 个点时写入一次。单批最多尝试 3 次，每次超时 3 秒。队列满或重试耗尽时记录错误并丢弃相应数据，设备心跳继续工作。正常关闭时最多等待 10 秒排空队列，进程异常退出可能丢失未落盘的样本。
4. [查询层](../../../server/internal/service/metric/query.go)通过 Prometheus 官方 `promql.Engine` 和 `storage.Queryable` 读取数据。SQL、Remote Read 和兼容查询 API 都提供原始点，函数、向量运算和聚合在 Server 执行。

## 配置存储

通过[配置服务](../settingService/readme.md)读取 `~/.agentuse/settings.yaml`。启动参数优先于环境变量和配置文件。修改后重启 Server。每次启用一个后端，切换时不会复制历史，也不会在远端故障时自动写入本地。

### 当前数据库

无需额外配置。以下是默认值。

```yaml
metric:
  driver: database
  retention: 7d
```

[迁移 0001](../../../server/internal/database/0001_baseline.go)为 SQLite、MySQL、PostgreSQL 创建两张表。[本地存储](../../../server/internal/service/metric/database.go)使用规范化标签集（含名称和工作区）的 SHA-256 指纹标识序列，并缓存序列 ID。

| 表 | 内容 |
| --- | --- |
| `metric_series` | 序列 ID、工作区、指标名、标签 JSON、唯一指纹和创建时间 |
| `metric_samples` | 联合主键 `(series_id, timestamp_ms)` 与双精度数值。相同序列同一毫秒保留首个值 |

每分钟分批删除超过保留期的采样和失去采样的旧序列。按每台设备 11 个指标、每 10 秒一次估算，100 台设备每天约 950 万个点。规模较大时建议使用独立时序存储。

### Prometheus

在 Prometheus 上启用 `--web.enable-remote-write-receiver`，并将读写接口限制在可信网络。AgentUse 主动推送，使用 Snappy 压缩的 Remote Write 1.0 和 Remote Read 样本协议。

```yaml
metric:
  driver: prometheus
  remote_write_url: http://prometheus:9090/api/v1/write
  remote_read_url: http://prometheus:9090/api/v1/read
```

### 兼容时序数据库

以下示例使用单机 VictoriaMetrics。`query_url` 为查询服务根地址。远端需要支持向 `/api/v1/query` 提交范围向量选择器并返回带原始时间戳的 Matrix。只支持标量或聚合查询的服务无法提供该能力。

```yaml
metric:
  driver: remote
  remote_write_url: http://victoriametrics:8428/api/v1/write
  query_url: http://victoriametrics:8428
```

两种远端模式都要求 `remote_write_url`，并在 `remote_read_url` 和 `query_url` 中二选一。优先选 Remote Read。保留期由远端控制。可在 `metric.tenant` 配置固定的 `X-Scope-OrgID`，通过环境变量 `AGENTUSE_METRIC_TOKEN` 注入 Bearer 凭据。跨网络传输请使用 HTTPS。[远端适配器](../../../server/internal/service/metric/remote.go)用 `agentuse_server` 标签区分不同 Server 的数据，值来自服务端 CA 的 ServerID。更换 CA 会改变这一标识。

其他配置键对应 `AGENTUSE_METRIC_` 加大写字段名，或 `--metric-` 加连字符形式的字段名，例如 `AGENTUSE_METRIC_REMOTE_WRITE_URL` 和 `--metric-remote-write-url`。

## 设备指标

所有设备序列都有 `namespace` 和 `device_id`。使用设备的原始 ID，例如 `dev_123`。负载和用量取 Client 采样时间，在线状态和运行数取 Server 接收时间。缺失指标不补零。

| 名称（统一前缀 `agentuse_device_`） | 含义 |
| --- | --- |
| `online`、`active_runs` | 心跳记录在线值 1 和当前活动运行数，正常检测到断开时两者记 0 |
| `load1`、`load5`、`load15` | 1、5、15 分钟平均负载 |
| `cpu_used_cores`、`cpu_total_cores` | 已用与总逻辑核数 |
| `memory_used_bytes`、`memory_total_bytes` | 已用与总物理内存 |
| `disk_used_bytes`、`disk_total_bytes` | 会话工作目录所在文件系统的已用与总容量 |

设备详情展示近 1 小时、6 小时、24 小时或 7 天的趋势。使用率按每个时间桶的平均用量除以平均总量计算。离线后保留历史，重置清空快照，历史按设备 ID 保留到过期。已删除设备的序列不再可查。

## PromQL 查询与权限

[接口](../../../server/internal/controller/metrics.go)接受 GET 查询参数或 POST 表单。使用用户令牌或登录会话。Server 先校验工作区成员，再把工作区和当前可见设备范围应用到每个选择器，最后才聚合。私有设备仅本人和工作区管理员可查。直接访问外部数据库将绕开 AgentUse 的权限控制，请单独保护其凭据。

| 路径（相对于 `/apis/agentuse.net/v1/namespaces/{namespace}`） | 参数 |
| --- | --- |
| `/metrics/query` | `query`、可选 `time`，默认现在 |
| `/metrics/query_range` | `query`、`start`、`end`、`step` |

时间可用 Unix 秒或 RFC3339，步长可用秒或 `30s`、`5m` 等时长。响应使用 `status` 和 `data.resultType / data.result`。区间最多 31 天、每序列 11000 个求值点。每个 Server 最多同时执行 4 个查询，查询超时 10 秒，采样上限 100 万。即时向量按 Prometheus 默认回看 5 分钟，查看当前在线状态请使用设备列表。

```sh
curl -G "$SERVER/apis/agentuse.net/v1/namespaces/default/metrics/query" \
  -H "Authorization: Bearer $TOKEN" \
  --data-urlencode 'query=100 * avg_over_time(agentuse_device_cpu_used_cores[5m]) / avg_over_time(agentuse_device_cpu_total_cores[5m])'
```

```promql
max_over_time(agentuse_device_memory_used_bytes{device_id="dev_123"}[24h])
```

## 接入其他指标

业务服务可以调用 `MetricService.Record(ctx, samples...)`，也可通过 [Gather](../../../server/internal/service/metric/registry.go) 定期采集工作区独立的 Prometheus Registry。支持 Gauge、累积 Counter 和经典 Histogram 的 `_bucket`、`_sum`、`_count`。生产者维护累计值和采样周期。当前内置生产者为设备心跳。

```go
err := services.MetricService.Record(ctx, metric.Sample{
    Name: "agentuse_queue_depth",
    Labels: map[string]string{"queue": "dispatch"},
    Value: float64(depth),
    Timestamp: time.Now(),
})
```

传入已绑定工作区的上下文。名称以 `agentuse_` 开头，每次最多 256 个样本，每个样本最多 16 个标签。`namespace` 和 `agentuse_server` 由服务控制。带 `device_id` 的序列遵循设备权限，其他序列对工作区成员可见。接入其他私有资源前需先实现相应可见范围。避免把会话 ID、Run ID、用户文本、凭据和任意 URL 放进标签。

每个工作区的内置时序资产 `agentuse` 将查询转发至本服务，按查看者可见设备过滤。详见[页面服务](../pageService/readme.md)。
