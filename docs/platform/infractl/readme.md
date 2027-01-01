# infractl 基础设施适配器

[English](readme.en.md)

**当前实现仅用于 AgentUse Server。** 同一台 Server 可以支持 AWS、阿里云和 Google Cloud，同时在一个新空间里显示零个供应商。适配器随 Server 编译，授权由空间管理员在「设置 → 供应商」登记。添加两份 AWS 授权会得到两条独立的数据库记录，共用一个 AWS 适配器。

## 一次资源盘点如何工作

1. 前端读取 `GET /apis/agentuse.net/v1/namespaces/{namespace}/provideradapters`。表单从 `spec` 获得授权方式、凭据字段、管理参数和可用操作。`status.available` 仅表示 Server 找到了所需程序，`status.missing` 列出缺失的程序。读取目录不会连接云端。
2. 管理员提交授权。[供应商服务](../providerService/readme.md)校验参数，调用 `verify` 确认账号，将授权和加密凭据保存到 `v2_providers`。启动 Server 不创建授权，也不盘点资源。
3. 管理员点击「刷新资源」。未指定区域且授权未限制区域时，Server 先调用 `regions`。随后按区域、类型分别调用 `list`，仅把允许的资源字段写到该授权的 `inventory`。单个范围失败保留旧结果和时间。全部失败保留整份清单。没有定时刷新和过期时间。
4. [节点服务](../nodeService/readme.md)从已保存的清单计算 SN 和导入状态。用户按 SN 导入，导入的主机和容器均为观察节点。即使适配器暂时不可用，仍能查看和导入已有清单。
5. 创建云容器须有管理授权。节点服务检查授权 UID、账号、区域、节点归属与规格，再由供应商服务读取凭据执行。节点服务保存运行代次、外部 ID 和到期时间，[操作服务](../operationService/readme.md)记录操作。适配器没有数据库连接、状态文件、调度器或单独的审计表。

## 本地 Docker 供应商

`local` 适配器让 Server 用本机 Docker 验证完整的供应商流程。先按[供应商服务](../providerService/readme.md)授权，再在设置中登记。独立调试可用以下命令，调用者需要能访问 `/var/run/docker.sock`。

```sh
bin/agentuse infra capabilities local
echo '{"provider":"local","authType":"docker"}' | bin/agentuse infra verify
# 将上一步返回的 account 填入下面的 profile
profile='{"provider":"local","authType":"docker","region":"local","account":"<engine-id>"}'
echo "$profile" | bin/agentuse infra list container
```

- `verify` 读取 Docker Engine ID。后续操作核对该 ID，区域固定为 `local`。只列出容器，包括已经停止的容器。清单展示完整 ID、名称、镜像和状态。
- 使用下文的单容器示例时把区域改为 `local`，无需云网络参数。镜像在本机缺失时由 Docker 拉取。端口仅声明在容器内，不自动发布到宿主机。
- 创建时以节点 ID 派生 `net.agentuse.infractl.node` 标签，以代次生成容器名。同代重试复用已有容器。只按标签和名称核实后的完整 ID 操作，拒绝覆盖更新的代次。重启换代、停止、到期或删除会移除原受管容器及其匿名卷。请勿在其中存放需要保留的数据。
- Server 负责 TTL 回收。独立 CLI 调用后请主动执行 `delete -f`。该适配器不接收远程地址、宿主目录挂载或 Docker 参数。

## 命令和边界

| 命令 | 结果与约束 |
| --- | --- |
| `info`、`capabilities [provider]` | 本地目录，可按适配器名查看版本、运行依赖与能力 |
| `verify` | 返回 `{"account":"..."}`。AWS 和阿里云通过 STS 识别账号，Google Cloud 核验指定项目 |
| `regions` | 返回区域名数组。默认区域只用于身份和区域查询 |
| `list machine`、`list container` | 返回单区域的 `id`、`scope`、`name`、`phase`，可含规格、可用区及 IP |
| `get machine ID`、`get container ID` | 从该区域实时清单精确匹配唯一外部 ID，缺失或重名时报错。网页查看已保存清单不会调用它 |
| `apply -f`、`start -f`、`restart -f` | 仅受管容器。使用稳定节点 ID 标识所有者，运行代次标识一次部署。重试复用同一代，改镜像或重启要增加代次 |
| `stop -f`、`delete -f` | 核对所有者后释放受管负载。Server 停止时保留节点规格，删除时等待云端清理确认 |
| `run` | 从标准输入接收完整的版本化 JSON 请求，供协议测试 |

Server 将创建、更新、启动和重启映射为 `apply`。续期仅更新 Server 的 TTL。云主机写操作、云日志和异步云任务查询未开放，能力清单不声明这些操作。云端容器目前只接受单应用镜像和端口。Cloud Run 要求一个 TCP 端口。数据库和网络等其他资源类型留待扩展。

## 协议与适配器开发

仓库根目录下的 [infractl](../../../infractl) 与 [harnessctl](../../../harnessctl) 同级。Server 和独立 CLI 都调用同一个 Go 入口。每次调用在独立进程中运行一份可信适配器，向标准输入写一条 JSON 请求，读取一份 JSON 结果。以下示例展示请求形状，凭据为占位符。

```json
{
  "apiVersion": "infra.agentuse.net/v1",
  "profile": {
    "provider": "aws", "account": "123456789012", "region": "us-east-1",
    "authType": "access_key",
    "credentials": {"accessKey": "<AK>", "secretKey": "<SK>"}
  },
  "command": {"action": "list", "spec": {"type": "machine"}}
}
```

写操作包含 `command.nodeID`、`command.revision` 和经过校验的节点规格。可附带上一次返回的 `externalID`。成功部署返回 `phase=Running` 和非空的 `externalID`，清理成功返回 `phase=Stopped`。请求上限 1 MiB，响应上限 8 MiB，单次调用最长 4 分钟。错误只返回固定说明，避免暴露云 CLI 的原始报错。适配器代码具有 Server 进程权限，只允许随构建审核引入。

1. 在 `infractl/adapters/<name>/` 新增 `manifest.json` 和 `adapter.py`，参考 [AWS](../../../infractl/adapters/aws/manifest.json)。声明名称、版本、协议版本、所需程序、默认区域、授权字段、管理选项和资源动作。影响盘点范围的选项标记为 `discovery`。
2. 实现 `Adapter(BaseAdapter)` 的 `authenticate` 和 `perform`，分别处理凭据和云 API 调用。共享运行时负责按 ID 查询和标准运行报告。非验证调用必须复核账号，写操作必须核对资源归属。禁止把密钥放在命令行、资源标签和输出里。
3. 补齐模拟云端测试，运行 `python3 -B -m unittest discover -s infractl` 和 `go test ./infractl/... ./server/internal/service/provider ./server/internal/service/node`，重新构建 Server。不能从浏览器上传可执行代码。

## 独立调试

```sh
go build -o bin/agentuse ./cmd/agentuse
bin/agentuse infra info
bin/agentuse infra capabilities aws
bin/agentuse infra verify < profile.json
bin/agentuse infra list machine < profile.json
```

`profile.json` 只含上例的 `profile` 对象。使用受保护的临时文件或密钥管理工具提供标准输入。调试命令直接使用调用者提供的云权限，不读取 Server 数据库，也不会自动获得平台的审计和到期回收。下例可供 `bin/agentuse infra apply -f app.yaml < profile.json` 使用。需先在 profile 的 `options` 中设置对应云的网络与执行身份。可在 `spec.providerOptions` 补充选项，不能覆盖 profile 中不同的值。创建可能计费，调试后使用同一文件执行 `delete -f app.yaml`。

```yaml
apiVersion: infra.agentuse.net/v1
kind: Container
metadata:
  name: demo-web
  revision: 1
spec:
  region: us-east-1
  containers:
    - name: app
      image: nginx:alpine
      ports:
        - name: http
          containerPort: 80
```

## 统一部署下的 Infra（目标设计）

[统一程序](../agentuse/readme.md)通过 `agentuse infra` 暴露一套适配器。Server 可在自身节点执行，也可经获准的 Client 路径把操作交给目标节点。目标端核验引擎身份、资源归属、代次和本地授权。上级只接收允许公开的能力和结果。供应商凭据留在持有授权的一侧，不随任务逐级转发。

整合 Docker 和 Podman 时须保留 [Node 容器组](../nodeService/readme.md) 的有序初始化、常驻 Sidecar、共享网络与卷、重试和清理语义。仅支持单容器的适配器在创建前拒绝不支持的规格，禁止静默只运行第一个容器。

## TODO

- 第三方适配器的签名、隔离、分发及升级策略另行设计。
