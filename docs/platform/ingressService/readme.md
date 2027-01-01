# ingressService · 入口服务

[English](readme.en.md)

> [统一部署设计](../agentuse/readme.md)中，`agentuse server ingress` 管理入口策略，`agentuse client proxy` 转发已授权的流量，`agentuse harness context port` 按 Run 身份申请或关闭预览。途经中继不会增加一份独立的入口授权，也不会延长有效期。

> **实现范围**　[节点服务](../nodeService/readme.md)提供端口目标，入口服务已接管 [AgentUse 代理预览](../agentuse-proxy/readme.md)。下文的通用入口 API、节点直连和云入口仍在规划中。

**用户为每个节点端口选择访问方式。** 一个 Ingress 只连接同一工作区内的一个具名节点端口。一个端口可绑定零到多个 Ingress。创建节点只运行应用，创建入口才提供选定的访问路径。用户可以只选节点直连、只选 AgentUse 代理、同时使用两者，或保持无入口。

[![公网直连与 AgentUse 代理分别连接同一节点的 web 端口，第二个节点也可监听相同的容器端口。](./routes.svg)](./routes.svg)

## 1. 同一个应用的两条入口

在「节点 → pr-17 → 端口 → web」点击「添加入口」。界面按位置列出支持的类型、访问范围、鉴权方式与有效期，展示不可用原因。用户显式选择类型。公网或内网直连还要选择宿主节点允许的监听地址和端口。入口列表分别展示实际地址、状态、到期时间、访问设置和历史。

下面两个对象都引用[节点示例](../nodeService/readme.md)中的 `pr-17/web`，可以单独 apply。资源属于 `agentuse.net/v1`。kubectl 可用 `kubectl get ingresses.agentuse.net -n default` 指定 API 组，避免与 Kubernetes 的 `networking.k8s.io` 同名资源混淆。

```yaml
apiVersion: agentuse.net/v1
kind: Ingress
metadata:
  namespace: default
  name: pr-17-preview
spec:
  nodeRef: pr-17
  portRef: web
  type: agentuse-proxy
  ttlMinutes: 60
---
apiVersion: agentuse.net/v1
kind: Ingress
metadata:
  namespace: default
  name: pr-17-public
spec:
  nodeRef: pr-17
  portRef: web
  type: node-public
  hostPort: 18080
  ttlMinutes: 30
```

假设公网地址已直接配置在宿主节点网卡上，且防火墙允许访问。前 30 分钟，两条路径都可用。第 30 分钟关闭 `18080` 监听和该入口的连接，代理预览继续。第 60 分钟预览也关闭。节点仍会运行到自己的期限，除非用户提前停止。旧公网地址一旦分配给别的服务，收藏该地址的人可能访问到新服务，直连应用必须自行鉴权。

## 2. 入口驱动

| `spec.type` | 适用位置 | 访问路径与身份 |
| --- | --- | --- |
| `agentuse-proxy` | 宿主节点、具备可达上游的云节点 | 浏览器经过 Server，使用平台登录和入口授权。默认 `/proxy/<preview_id>/`，也可用独立预览域名 |
| `node-public` | 有可用公网地址或已配置公网映射的宿主节点 | 浏览器直达宿主节点，依赖网络策略和应用鉴权。公网地址、NAT 与防火墙需事先配置 |
| `node-private` | 有可用内网接口的宿主节点 | 在指定内网接口监听，供可路由的局域网或 VPN 用户访问。限制来源网段 |
| `cloud-native` | 提供受管服务地址和可撤销访问策略的云位置 | 使用云服务地址，由提供商 IAM、网络策略和应用鉴权控制。首个候选为 Cloud Run |
| `load-balancer` | 后续扩展 | 使用已授权的负载均衡器和监听规则，另行评估证书、费用和回收 |

首期面向 HTTP 应用，按驱动能力支持 WebSocket 升级。入口类型没有隐式默认值。创建前校验位置能力、协议、授权和有效期。失败时返回具体原因，禁止在代理、直连或云入口之间自动切换。网络、TLS 或短期授权要求不满足时拒绝创建。

### 目标节点与监听节点

`nodeRef` 指向工作负载节点，`portRef` 指向它的具名应用端口。绑定时固定节点 UID、端口 ID 和运行代次。示例中 `pr-17` 拥有 `web`，实际的 Docker 回环映射在其宿主节点 `worker-01`。驱动解析该宿主上获授权的 Client 连接，另存监听节点 UID 和连接 ID。此时 `pr-17` 内部无需安装 Client。应用直接运行在主机上时，目标与监听节点可以相同。

**生命周期归属。** 创建时服务端从 `nodeRef` 解析本工作区的 Node，将其 `apiVersion`、`kind`、`name` 和 `metadata.uid` 投影到入口的只读 `metadata.ownerReferences`，作为唯一直接所有者。`pr-17-preview` 与 `pr-17-public` 都只列 `pr-17`，不列监听宿主 `worker-01`。该引用由服务端维护，提交时可省略，冲突的引用会被拒绝。`nodeRef + portRef` 决定流量目标。停止节点或关闭入口仅撤销路径并保留配置。删除目标节点登记则先撤销路径，再回收入口对象并保留审计。反向删除入口不影响节点。

Docker 和 Podman 的入口绑定整个容器组的具名端口。示例里的 `web` 容器声明 `web:80/TCP`，`health` 只监听组内 `127.0.0.1:8081`。入口不接收 `containerRef`，也不能发布未声明的内部地址。同组共用 IP 和端口空间，声明成员名只用于定位和审计，无法隔离组内进程。需要独立访问边界时拆成不同节点。

多层嵌套时，监听节点必须有可验证的路径到达指定端口。不能沿父链自动寻找公网地址。路径不通或授权不足时拒绝发布。重置某条连接只撤销依赖它的绑定，同名节点重建不会继承旧路由。由云驱动管理的入口可以不依赖 Client。

### AgentUse 代理

沿用 [agentuse-proxy](../agentuse-proxy/readme.md) 的两种预览地址、来源校验、一次性启动票据、短期 Cookie 和每次请求的权限复查。Server 转发前剥离平台凭据。每次开启分配新的预览 ID，连接池按入口 UID、开启代次和运行代次隔离。

- 宿主节点复用独立的 `/data` 数据通道、TLS 和 yamux。同一连接的多条代理入口共用托管隧道。Client 按已确认的运行代次和组网络沙箱身份生成回环目标白名单，热更新 Proxy。隧道只接受登记的入口和代次，不接受请求方指定的 IP 或目标端口。
- 云端由 Server 访问已核验的私网目标或受 IAM 保护的服务地址。ECI 或 Fargate 需要 VPC 路由及受限安全组，Cloud Run 需要受众正确的调用令牌。凭据只发往已核验的目标。网络不通时直接报告，禁止自动开放公网。

### 宿主节点直连

Client 在现有 `/api/client/ws` 控制通道上接收配置，独立的本地监听器接受流量，转发到 Docker 或 Podman 的组级回环映射。直连流量不经过 Server 或 `/data`。例如 `203.0.113.10:18080 → 127.0.0.1:49152 → pr-17:80`。增加或关闭监听器无须修改组级发布端口，也不会重建容器组。

- 只允许选择宿主节点管理员开放的接口和端口范围。`bindAddress` 省略时要求恰有一个符合该类型的地址。禁止默认监听所有网卡。宿主节点上报的出口公网 IP 无法证明可以接收入站连接。存在 NAT 时须明确配置可验证的外部地址和端口映射，区分本地绑定地址与发布地址。禁止自动修改路由器、防火墙或云安全组。
- `hostPort` 可指定或留空由宿主节点分配。Client 在同一物理主机上统一管理所有登记和工作区，按网络命名空间、传输协议、监听地址与端口检测冲突，考虑通配监听和 IPv4/IPv6 双栈。以操作系统实际绑定结果为准，持有监听套接字后再报告成功。固定端口被占用返回 `PortInUse`，不偷偷换号，也不泄漏占用者信息。
- 本机已监听和外部可达分别展示为 `Listening` 和 `Reachable`，无对应网络探测时后者标为未知。公网直连必须明确告知用户会绕过平台登录，要求应用或前置网关提供所需认证和 TLS。仅修改平台成员权限无法阻断已知地址的外部用户。

### 云原生入口

通过云配置指定的身份创建或授权访问路径。资源记录保存提供商返回的规则和授权 ID。关闭只撤销该入口拥有的规则，保留节点及其他入口依赖的权限。若共享策略无法独立撤销，或驱动无法保证到期失效，拒绝相应组合或期限。Cloud Run 的单个应用端口仍可同时使用平台代理与云端授权路径。云服务的基础地址可能一直存在，撤权的对象是该入口授予的访问能力。

## 3. 生命周期和故障处理

1. **创建。** 在事务中解析 `nodeRef` 和 `portRef`，固定工作区、节点 UID、端口 ID 和运行代次。检查目标就绪、类型和权限，保存入口、含幂等键和审计快照的操作记录。工作者按入口 UID 和开启代次执行驱动操作。首次创建申请开启，成功后回填实际地址。相同 apply 不重复开通、不续期。
2. **使用。** 端口和类型引用创建后固定。改目标或类型应创建新入口，便于并行验证再切换。`status` 包含 `phase`、`conditions`、`observedGeneration`、`runtimeRevision`、`address`、`expiresAt` 和脱敏的失败原因。`Pending`、`Active`、`Closing`、`Closed`、`Expired`、`Failed`、`Unknown` 分别表达开通进度与异常。首次开通失败要回收已分配的部分资源。
3. **到期。** 默认 60 分钟，从受理开启起计。截止时间不晚于节点截止时间。仅经授权的人可显式选 `ttlMinutes: 0`，表示入口不设额外期限。节点续期不会自动延长入口。AI 只能在策略上限内申请有限期入口。关闭或到期后保留配置，重新开启须显式调用 `open` 并重新校验，旧授权票据作废。
4. **撤销。** 关闭、删除、失去目标使用权或节点结束时，先禁止新增连接，再撤销票据和路由，关闭该入口的监听与连接。外部回收结果未确认时保留 `Closing` 或 `Unknown` 并重试。删除仅在驱动确认后完成。其他入口不受影响。
5. **断线恢复。** Client 端使用短期、绑定运行代次的控制租约，复用心跳续租，租约不能延长业务 TTL。失联后最迟在租约或业务期限先到时关闭直连监听和旧流。Client 发现整组终止、沙箱丢失或回环映射变化时立即撤销绑定，防止回环端口被复用。Server 重启后按数据库中的截止时间和实际资源重新核对。独立宿主节点与云入口的撤销可能有延迟，管理界面须显示待确认，不能承诺离线时即时撤销。
6. **成员恢复。** 组内应用或常驻 Sidecar 重启、`Ready=False` 或就绪状态未知时，本地驱动暂停转发、断开旧流并标记 `Pending`。初始化容器正常完成不会触发撤销。恢复时重新校验组就绪、目标可达、授权、控制租约和期限，仅当节点 UID、端口 ID、运行代次、沙箱和映射都未变且仍请求开启时恢复原入口。暂停期间 TTL 继续计时。整组替换必须重新开启。

## 4. 授权和会话审计

沿用[资源权限](../permissionService/readme.md)。创建入口需要节点编辑权和目标位置对该入口类型的授权。公网发布须由宿主节点管理员明确允许。入口默认私有，`viewer` 查看脱敏状态，`user` 可以使用平台代理预览，`editor` 可以启停和续期。所有者或工作区管理员管理共享与删除。每次开启或续期复查目标授权。直连与云原生入口的管理权限只约束控制面，访问者由实际数据路径鉴权。

拟议 [Client 上下文命令](../../client/context.md) 为 `context ingress create pr-17-preview --node pr-17 --port web --type agentuse-proxy --ttl-minutes 60`、`context ingress list` 和 `context ingress close pr-17-preview`。AI 使用当前 Run 的明确授权，不能根据宿主节点权限自行切换到公网。父会话协调者可查看并关闭自己委派的直接子会话创建的入口，不能借此换目标、续期、扩大可见性或删除节点。

由[操作服务](../operationService/readme.md)区分 `user`、`agent`、`system`。子对话 C 打开、父对话 P 关闭时，开启记录的协调者为 P、执行者为 C，关闭记录只有协调者 P。原始来源 C、监听节点、目标节点及端口在入口和请求快照中保留。代理可记录预览票据签发，直连访问不经过 Server。

## 5. 存储和 API

| 已建表 | 主要内容 |
| --- | --- |
| [`v2_ingresses`](../../../server/internal/database/models/ingresses.go) | 工作区、UID、活动名称唯一、所有者、节点 UID、端口 ID、类型、驱动配置、期望状态、开启代次、TTL、截止时间和来源会话 |
| [`v2_operations`](../../../server/internal/database/models/operations.go) | 以 `resource_type=node_port` 和端口 ID 查询历史。排除密钥、Cookie 和票据 |

`v2_ingresses.binding` 保存当前沙箱、映射、发布地址及云规则引用。监听节点、设备、运行代次、预览 ID 和租约直接存列。旧代次未清理时保留清理任务的 `request.cleanupTarget`，确认撤销后才能重新开启。详见[节点存储](../nodeService/readme.md)。

元数据和共享分别复用 `resource_metadata` 及权限服务。通过[指标服务](../metricService/readme.md)记录可观测的连接量和开通耗时。以下拟议接口使用 `/apis/agentuse.net/v1/namespaces/{namespace}` 前缀。网页、kubectl 和 Run 使用同一套校验，支持普通 apply，不支持 Watch。

| 操作 | 接口 |
| --- | --- |
| 查询位置支持的方式和限制 | `GET /ingressclasses?nodeRef={node}` |
| 列表、创建和按节点筛选 | `GET/POST /ingresses`、`GET /ingresses?nodeRef={node}` |
| 详情、配置和删除 | `GET/PUT/PATCH/DELETE /ingresses/{name}` |
| 状态、历史和共享 | `GET /ingresses/{name}/status`、`GET /ingresses/{name}/events`、`GET/PUT /ingresses/{name}/access` |
| 开启、续期和关闭 | `POST /ingresses/{name}/{open,renew,close}`，每次选择一个动作 |
| 签发平台代理预览票据 | `POST /ingresses/{name}/preview`，仅限 `agentuse-proxy` |

异步动作返回 `202` 和操作 ID，使用 `Idempotency-Key` 去重。同步检测到占用或并发版本冲突返回 `409`，异步绑定失败写入状态。无授权返回 `403`，不支持的配置返回 `422`。

## 6. 迁移与验收

AI 先用 `agentuse harness context node report` [登记进程或容器](../nodeService/readme.md)，将返回的 `node_id` 作为 `NODE_ID`。预览绑定到子节点，父节点的 Client 负责转发。

当前[预览实现](../../../server/internal/service/ingress/service.go)保留 `/devices/{id}/ports`、`/deviceports` 和 `agentuse harness context port open PORT --node NODE_ID`。对外的预览 ID 是入口 ID。[Go 服务层](../../../server/internal/service/nodequery/queries.go)按 namespace、节点 ID 和端口 ID 关联 `v2_ingresses` 与 `v2_node_ports`，只查询 `preview_id = id` 且目标为 TCP 的 `agentuse-proxy` 入口。开关和有效期取自入口，端口号取自节点端口。开启预览必须有对应节点。入口默认有效 60 分钟，用户可显式指定 0 表示永久，智能体只能指定 1 至 1440 分钟。到期后停用人工入口，删除智能体临时入口。

上文的通用入口 API 和其他驱动属于规划。v1 离线导入通过已验证的 Client 绑定确定预览所属节点，并将历史事件转为操作记录。导入前需先清理无绑定的预览。

验收覆盖同机同容器端口、跨工作区争用固定监听端口、同一个端口同时开代理与直连、关闭一个入口不影响另一个、断线期间到期、Server 重启、同名节点重建、父子会话审计及云端回收失败。切换前确认旧绑定不能转发到新容器。
