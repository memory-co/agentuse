# nodeService · 节点服务

[English](readme.en.md)

**Node 是工作区内可独立管理的运行环境。** 一台主机、云虚拟机、已登记的进程或一组共享网络与生命周期的容器都可以是一个节点。能否在它上面再创建节点，取决于运行能力、资源和授权。

[节点服务](../../../server/internal/service/node/service.go)负责节点树、权限、Client 关联和[异步操作](../../../server/internal/service/node/lifecycle.go)。[客户端服务](../clientService/readme.md)验证 Client 公钥签名，管理执行框架。[入口服务](../ingressService/readme.md)管理代理预览。[操作服务](../operationService/readme.md)按资源 UID 记录发起人、AI 所属 Run 和协调者、执行者对话。

`/{namespace}/node` 统一展示节点。每个节点最多有一个 Client，直接在节点详情中注册、查看负载、设置执行框架和管理端口。移除 Client 会保留节点和节点分类。

### Server 自身节点

在[统一程序与级联部署](../agentuse/readme.md)中，**每个 Server 启动后都能在节点页看到自己**。这条 Node 代表 AgentUse 所在的运行环境，Server、Client 是运行角色。第一次启动、尚未接入上级或没有创建过渠道时，这条记录也应存在。

1. 业务库、实例身份和默认空间就绪后，复用 [Client 的 SN 规则](../clientService/readme.md)。本机原生安装用 `machine`，容器内安装用 `container`。即使容器能访问宿主 Docker，也只代表当前容器。用独占数据卷保存本机 SN。
2. 默认在 `default` 按 `(namespace, id = SN)` 原子查找或创建。新增时同步写入闭包自身行。已有记录须核验本机身份与绑定，确认一致才刷新角色、版本、心跳、负载和可用能力。保留名称、分类、父子关系与授权。身份冲突时拒绝接管并报告原因。重启、开启 Client 或增加 Profile 均不新增本机行。
3. Server 为本机自动生成 `profiles/self.yaml`，Client 通过 `127.0.0.1` 上的 WebSocket 接入，复用心跳、调度和任务授权。所有 Profile 共享同一份并发额度。
4. 本机存在不意味着可调度或可控制。调度检查 Harness、容量及使用权限。管理子容器检查 Infra、引擎和授权。禁止经普通节点操作删除、停止或重置承载当前 Server 的自身节点。服务重启和升级走实例管理入口。

恢复[聊天渠道](../channelService/readme.md)前先确定本空间的自身节点，渠道仍各占一个 `process` 子节点。已有的 `server-*` 占位记录需要显式核实归属后再迁移子节点和闭包路径，不能仅凭名称自动合并。

### Server 托管的渠道进程（当前实现）

默认空间复用启动时登记的 Server 节点。其他空间首次创建[聊天渠道](../channelService/readme.md)时登记所在主机。每个渠道在该主机下独占一个 `process` 节点。空间管理员可以在节点详情启停或重启，在渠道设置中修改配置或删除渠道。系统节点不接受 Client 注册、任意命令、迁移或共享。

[进程管理器](../../../server/internal/service/node/process.go)按节点期望状态运行 `agentuse server channel run --id <UID>`。重启时先回收旧进程，异常退出后按退避间隔恢复，Server 重启时重新启动应运行的渠道。连接中断由渠道进程自行重试。监控数据包括 PID、CPU、常驻内存、启动时间和重启次数。最近 100 条进程日志仅在内存中保留生命周期和连接状态，操作历史单独持久化。

### 一台主机、两份登记

假设同一台主机向两个 Server 上报。主机只运行一个 Client。`~/.agentuse/setting.yaml` 中的 `profiles: [work, lab]` 选中两份文件，各自的登记在所在 namespace 内绑定节点。

| 本机 Profile | Server / namespace | Client 登记 | 绑定的 Node |
| --- | --- | --- | --- |
| `profiles/work.yaml` | `work.example.com / default` | `dev_a` | `worker-01` |
| `profiles/lab.yaml` | `lab.example.com / research` | `dev_b` | `runner-02` |

两份 Profile 可使用相同的节点 SN，例如 `machine-ab123`。节点名称可以不同。每个 Server 各自签发登记密钥，协议的 `deviceID` 对应 `nodes.client_id`，用于投递任务。修改 Profile 文件名不会改变 SN。

两条连接共用主机的执行容量。将同一主机接入多个 Server 前，应确认各方都有权在这台主机上执行任务。文件布局、密钥和注册流程见[客户端服务](../clientService/readme.md)。

### 先跑通一台主机

1. 升级 Server 和 Client。在有权调用本机容器引擎的账号下启动 Client，按需设置 `AGENTUSE_NODE_RUNTIMES=docker`、`podman` 或 `docker,podman`。默认关闭。只在信任该 Server 和节点管理者的主机启用。设备账号可运行用户指定的镜像，建议使用隔离的非特权引擎。
2. 在节点页点击「新建节点 → 手工接入」。新机器运行注册命令即可创建节点。对已存在的节点，直接在详情点击「注册 Client」。如已有待注册项，可选择它或提交 `POST /nodes/worker-01/connections` 和 `{"deviceID":"dev_…"}`。在目标机设置 `AGENTUSE_NODE_SN` 为节点 UID 后执行注册。
3. 要创建受管子节点，可将第 5 节示例保存成 `pr-17.yaml`，执行 `kubectl apply -n default -f pr-17.yaml`。用 `kubectl get nodes.agentuse.net -n default` 查看结果。节点页可查看操作、启停和续期。容器端口只映射到宿主回环地址的动态端口。
4. 临时节点默认运行 120 分钟。`POST /nodes/pr-17/renew` 可带 `{"ttlMinutes":30}`，从受理时重新计时。零表示永久，AI 必须使用有限期限。到期后停止并保留规格。断线期间 Server 保留回收请求，Client 进程仍在时也执行本地计时。Client 进程退出后需重新连接才能确认清理。

Server 默认拒绝 Run 票据控制受管节点的生命周期。确认允许运行中的智能体在本人绑定的执行设备上创建临时容器后，再设置 `AGENTUSE_NODE_AGENT_ACTIONS=1`。票据可用 POST 创建受管子节点，执行对话及其协调者在同一设备上可启停、重启或续期该节点。票据不能管理授权、云配置、设备绑定或删除节点。

### 供应商接入

「手工接入」和「供应商接入」在同一弹窗内切换，切换时保留已填写的内容。手工接入在目标机器上注册 Client。供应商接入由空间管理员操作，可选云平台或 [Server 本机 Docker](../providerService/readme.md)。

本地供应商使用 `provider=local`、`region=local` 和 `providerRef`，不填 `parentRef`。每个节点对应一个容器。导入时 SN 为 `docker-<完整容器 ID>`，与 Client 上报相同容器的规则一致。创建受管容器时由 Server 分配稳定节点 ID，重启后外部容器 ID 可变化。

管理员在「设置 → 空间 → 供应商」登记[授权](../providerService/readme.md)，选中供应商并点击「刷新资源」。在「节点 → 新建节点 → 供应商接入 → 导入已有资源」勾选清单中的主机或容器。导入直接使用该授权持久保存的清单，不会再次访问云端。清单没有过期时间，若需最新状态，请先手动刷新再导入。移除观察节点不会删除云资源。

默认只导入资源。勾选「为新导入的节点生成 Client 安装命令」后，在每台目标机器上分别执行对应命令，注册成功后才能调度。已开启管理权限的供应商还可以选择「创建资源」，填写区域、镜像、端口和运行时长来创建云容器。创建可能产生费用。

Server 通过 [infractl](../infractl/readme.md) 操作云端和本机供应商容器。供应商授权与适配器能力必须同时允许创建。启动或重启会提交新的运行代次，续期仅更新 Server 上的到期时间。通过父节点执行的 Docker、Podman 和进程上报沿用现有 Client 链路。统一部署后，两条路径将共用 Infra，保留多容器和初始化容器语义。

### 从 Run 登记已启动的服务

AI 在执行机器上用原生命令启动服务。需要预览或跟踪时才登记，构建、测试等一次性命令无需登记。节点页不要求用户填写 Docker 启动参数。需要声明式管理容器组时仍可使用 API。

```sh
agentuse harness context node report --type process --pid "$PID"
# Docker / Podman
agentuse harness context node report --type container --provider docker --container-id "$CONTAINER_ID"
```

上面两条命令按服务类型二选一。拿到 `node_id` 后执行 `agentuse harness context port open 7788 --node "$NODE_ID" --ttl 60`。[登记接口](../../../server/internal/service/node/reported.go) `POST /apis/agentuse.net/v1/namespaces/{namespace}/conversations/{id}/nodes/report` 根据当前 Run 确定父节点。会话所有者必须拥有执行机器。同一智能体在同一会话重复登记同一实例会拿到相同的节点。协调者可跨机器查看和关闭直属执行会话的预览。

| 类型 | 节点 ID | Client 的核验方式 |
| --- | --- | --- |
| `process` | `<父节点 SN>-pid-<PID>` | 填实际监听的进程 PID。核对 Client 运行账号，记录程序名、工作目录、启动时间，省略命令行参数和环境变量。 |
| `container` | `<引擎>-<完整容器 ID>` | 用 `AGENTUSE_NODE_RUNTIMES` 启用对应引擎。将 TCP 端口映射到宿主回环地址，预览填宿主端口。 |

开启预览以及代理新建连接时都会检查端口归属。启动时间只用于识别 PID 复用或容器重启，不参与 ID 生成。Server 每 15 秒发起一轮检查，经父节点 Client 确认退出或启动时间改变后，清理子节点和关联预览，保留操作历史。仅 Client 离线时保留记录。重新启动的服务等旧记录清理后重新登记。

上报的子节点只跟踪运行状态，不能绑定独立 Client 或调度任务。关闭预览不会停止服务。服务生命周期由启动它的执行环境负责。

### 当前实现与规划的边界

当前 [Client](../../../client/internal/service/run/node_group.go) 在 Docker 和 Podman 上均使用 `registry.k8s.io/pause:3.10` 共享网络，支持顺序初始化、常驻辅助容器、共享卷、CPU 与内存上限、启动阶段探测和引擎重启策略。`requests` 只记录。当前状态是最近一次操作和设备心跳的投影。日志只读取当前本地容器。下文的自动身份合并、持续存活探测、资源预留、历史日志、云端日志、入口联动和自动接管属于目标设计。现有端口预览保持原路径。

## 1. 从一台 ECS 到两个访问入口

| 操作 | 平台如何记录 |
| --- | --- |
| 从阿里云导入 ECS `worker-01` | 创建一个 `machine` 节点。即使还没装 Client，也能查看云端电源状态 |
| 在 ECS 上登记 Client | 核验后把 Client 登记关联到 `worker-01`，节点数不变。主机关机和 Client 离线分别记录 |
| 在主机上启动 `pr-17` | 增加一个 Docker 子节点。两个应用、一个初始化容器和一个常驻辅助容器都是组内成员 |
| 让用户访问 `pr-17/web` | 代理预览 60 分钟、公网端口 `18080` 开放 30 分钟，共两条 Ingress。入口分别到期，节点可继续运行到自己的 120 分钟期限 |

[![云清单和 Client 登记合并到同一台虚拟机，节点可以逐层承载子节点，入口引用具体节点的端口。](./architecture.svg)](./architecture.svg)

图中另一个分支展示嵌套运行环境。`worker-01` 上的虚拟机 `build-vm` 可以继续承载 Podman 节点 `runner`。

### 服务边界

| 服务 | 负责什么 | 如何关联 |
| --- | --- | --- |
| nodeService | 管理节点身份、承载关系、规格、状态与端口 | `nodes.id` 标识节点，`parent_node_id` 指向直接宿主 |
| clientService | 校验签名、处理登记和心跳 | 待注册项存入 `v2_node_pendings`。验证通过后由 nodeService 写入节点 |
| [ingressService](../ingressService/readme.md) | 管理代理、直连和云入口的授权、地址及期限 | `node_id + port_id` 指向目标。声明端口后仍需显式创建入口 |

## 2. 节点表与身份

| 表 | 保存的内容 |
| --- | --- |
| [`v2_nodes`](../../../server/internal/database/models/nodes.go) | 每个 `(namespace, id)` 一行，`id` 就是规范化 SN。`name` 在 namespace 内唯一。 |
| `v2_node_closure` | 同一 namespace 内祖先和后代的距离，包括深度为零的自身行。 |
| [`v2_node_pendings`](../../../server/internal/database/models/clients.go) | 临时公钥指纹、登记 ID、namespace、所有者、名称、分类、可选目标节点 ID 和有效期。 |
| `v2_node_harnesses` | 每个登记及执行框架一行，记录可用性、版本和模型。 |
| [`v2_node_ports`](../../../server/internal/database/models/node_ports.go) | 每个 `(namespace, node_id, protocol, port)` 对应一个 TCP 或 UDP 端口。 |
| [`v2_ingresses`](../../../server/internal/database/models/ingresses.go) | 访问入口、开关、有效期和会话绑定。 |
| [`v2_operations`](../../../server/internal/database/models/operations.go) | 记录用户、智能体和系统执行的操作及其结果。 |

[Go 服务层](../../../server/internal/service/nodequery/queries.go)直接查询这些表。[客户端清单](../clientService/readme.md)合并已登记和待注册记录，[端口预览](../ingressService/readme.md)按代理入口查找对应的节点端口。两种查询都不依赖 SQL 视图。

`status.ports` 由节点声明的端口生成。创建本机 HTTP 预览时复用同一节点的 TCP 端口，缺少声明时建立临时端口。临时端口只通过有权限的预览接口展示。删除最后一个入口时只回收临时端口，规格声明的端口继续保留。

### 节点字段速查

| 字段 | 含义与示例 |
| --- | --- |
| `namespace`、`id`、`name` | `default`、`machine-ab123`、`worker-01`。同一 SN 可出现在不同 namespace。 |
| `owner`、`category`、`created_by` | 所有者、分类、创建者类型（`human` 或 `ai`）。具体操作人和对话由 operationService 记录。 |
| `parent_node_id`、`type`、`provider`、`provider_id` | 直接宿主、`machine`、`container` 或 `process`、驱动及云配置引用。 |
| `controllable`、`schedulable` | 是否由平台控制生命周期、是否已绑定可调度的 Client。两者互相独立。 |
| `client_id`、`client_public_key_hash` | 全局唯一的连接路由标识与当前公钥指纹。未绑定时为空。 |
| `client_status`、`client_version`、`client_last_seen_at` | 连接状态、版本和最近心跳时间。 |
| `capabilities` | Client 最近一次连接上报的能力数组，例如 `["node-docker","client-upgrade"]`。 |
| `hostname`、`local_ip`、`public_ipv4`、`public_ipv6`、`metrics` | 主机和网络信息、最近一次资源采样。 |
| `spec`、[`status`](../../../server/internal/database/models/node_status.go) | 期望规格含初始化、应用容器和期限策略。状态含运行代次、观察版本、云身份、操作和运行报告。 |
| `phase`、`expires_at`、`created_at`、`updated_at` | 生命周期、临时资源回收时间和记录时间。注册密钥有独立有效期。 |

### 一次操作，一条记录

节点操作以 `node` 和节点 UID 为目标。代理预览操作以 `node_port` 和目标端口 ID 为对象，快照包含节点 SN、入口 ID、端口号和来源会话。子对话 C 开启、父对话 P 关闭分别记录两行，均可按协调者对话 P 查询。详见[操作服务](../operationService/readme.md)。

## 3. 发现节点与绑定 Client

| `type` | `provider` 示例 | 一个节点代表什么 |
| --- | --- | --- |
| `machine` | `manual`、`aliyun`、`aws`、`gcp`、`kvm` | 一台物理机或虚拟机，包括 ECS、EC2 和 Compute Engine 实例 |
| `container` | `local`、`docker`、`podman`、`aliyun`、`aws`、`gcp` | 一个本地容器组、ECI 容器组、Fargate 任务或 Cloud Run 工作负载 |
| `process` | `local` | 由 Run 登记的父节点上的裸进程 |

Client 无需判断主机是否虚拟化。`provider` 决定如何管理负载。Client 的容器组支持多个容器和初始化容器，供应商接入目前每个节点支持一个应用容器。

云清单按提供商、账号、区域和资源 ID 生成稳定 SN。手工创建的机器和受管容器在创建时分配 SN。Docker 和 Podman 会将节点 ID 作为 `AGENTUSE_NODE_SN` 注入容器。普通主机的 SN 选择规则见[客户端服务](../clientService/readme.md)。

登记新节点时，已占用的 SN 会导致冲突。绑定已有节点须先明确指定目标，校验 namespace、所有者、类型和 SN，并确认目标未绑定且未进入删除流程。签名验证、绑定和删除待注册项在同一次注册流程内完成，数据库写入同一事务。重复提交同一密钥和 SN 可以取回已提交的登记结果。

### 如何判断能否执行任务

`controllable` 表示平台能通过驱动管理生命周期。`schedulable` 表示已登记 Client，断线时仍需检查 `client_status`。立即执行还需在线、执行框架可用、有使用权限且有空闲容量。待注册连接只展示绑定意图，不提供调度能力。

以下是查询已连接节点时返回的部分字段。

```yaml
apiVersion: agentuse.net/v1
kind: Node
metadata:
  namespace: default
  name: worker-01
  uid: machine-ab123
spec:
  type: machine
  provider: local
  management: observed
status:
  sn: machine-ab123
  phase: Running
  controllable: false
  schedulable: true
  connections:
    - {deviceID: dev_example, pending: false, connected: true}
  capabilities:
    docker: true
    podman: true
  harnesses:
    - {deviceID: dev_example, name: codex, available: true}
```

## 4. 查询层级与删除节点

`parent_node_id` 只记录直接宿主。创建来源和对话可查操作记录。

```text
worker-01  (Aliyun ECS · Client)
├── pr-17  (Docker)
└── build-vm  (KVM · Client)
    └── runner  (Podman)
```

例如，笔记本 A 调用云 API 创建 `worker-01`，只记录 A 是创建来源。若 另一个进程通过宿主 Docker Socket 启动容器，实际承载者仍为 `worker-01`。只有独立的嵌套运行时才会形成下一层。默认禁止透传宿主 Socket 和特权，嵌套虚拟化需单独配置并授权。

父子节点必须在同一个工作区。写入时锁定相关节点，拒绝自引用和环。按层校验宿主容量与工作区配额，汇总资源用量时避免重复统计。父节点关机后，失联子节点标记为未知并暂停入口。

### 一条查询取回后代

`v2_node_closure` 的主键为 `(namespace, ancestor_id, descendant_id)`。下例省略共同的 namespace。

| ancestor_id | descendant_id | depth |
| --- | --- | --- |
| worker-01 | worker-01 | 0 |
| build-vm | build-vm | 0 |
| runner | runner | 0 |
| worker-01 | build-vm | 1 |
| build-vm | runner | 1 |
| worker-01 | runner | 2 |

`v2_tree_down` 和 `v2_tree_up` 索引分别用于查询后代和祖先。

```sql
SELECT n.id, n.name, n.phase, c.depth
FROM v2_node_closure c
JOIN v2_nodes n ON n.namespace = c.namespace AND n.id = c.descendant_id
WHERE c.ancestor_id = ? AND c.namespace = ? AND c.depth > 0
ORDER BY c.depth, c.descendant_id;
```

仅查直接子节点可用 `nodes.parent_node_id`。在上面的查询中把 `c.depth > 0` 换成 `c.depth = 2`，结果只有 `runner`。

### 路径维护与所有权

- **写入。** nodeService 在同一事务中锁定相关节点，写入父指针、自身行及父节点所有祖先到新节点的路径（深度加一）。移动子树前拒绝把自身或后代设为父节点。保留子树内部路径，替换跨边界的路径，新深度为祖先至新父节点的距离加一再加子树内距离。删除时清除相关路径。闭包表占用的行数为每个节点的祖先数加一后求和，链状树最坏为平方级。
- **默认保护。** `spec.management` 表示能否托管资源。子节点的 `spec.deletionPolicy` 默认为 `restrict`，宿主销毁前必须先处理该子节点。只有具备授权的受管子节点可显式选择 `cascade`。逐层预检权限、共享依赖和删除策略，先撤销入口，再从叶到根回收。任何一步未确认都保留记录和重试状态。移除观察节点不销毁真实云主机。
- **派生所有者。** `metadata.ownerReferences` 只读。`cascade` 子节点返回直接宿主，`restrict` 和根节点返回空列表。Ingress 返回目标节点。引用包含 `apiVersion`、`kind`、`name` 和 `uid`（`nodes.id`），设置 `controller: false`、`blockOwnerDeletion: true`。拒绝通过 apply 改写引用。

## 5. 创建和管理子节点

「节点 → 新建」可登记已有主机、导入云资源或从镜像创建工作负载。在某个节点下新建时预填 `parentRef`，仅列出该节点实际支持且当前用户可使用的运行时。下例在 `worker-01` 的 Docker 上启动子节点，供[入口示例](../ingressService/readme.md)引用。

```text
worker-01
└── pr-17  (Node)
    ├── initContainers
    │   ├── prepare   → site/index.html
    │   └── health    → localhost:8081  (Sidecar)
    ├── containers
    │   ├── web       → :80/TCP        ← Ingress
    │   └── reporter  → site/status.txt
    └── volumes
        └── site      (emptyDir)
```

- `observed` 用于发现或登记的已有资源。默认只读云端生命周期，允许对独立授权的 Client 执行能力进行操作。移除登记或解除工作区关联不会销毁真实主机。主动接管必须单独核验云权限、真实身份、影响范围和授权，禁止用普通 apply 升级管理权。
- `managed` 用于平台创建或显式接管的资源。按驱动能力提供启停和回收。仅平台新建的临时容器或托管服务建议默认运行 120 分钟，自受理启动起算。已有主机、导入的 VM 和已登记设备不会自动获得销毁期限。AI 创建临时资源必须有策略允许的有限期限。停止临时工作负载保留规格，删除云主机须显式授权销毁。

### 完整示例 · pr-17

```yaml
apiVersion: agentuse.net/v1
kind: Node
metadata:
  namespace: default
  name: pr-17
spec:
  type: container
  provider: docker
  management: managed
  parentRef: worker-01
  deletionPolicy: restrict
  desiredState: Running
  ttlMinutes: 120
  restartPolicy: Always
  terminationGracePeriodSeconds: 30
  volumes:
    - name: site
      emptyDir: {}
  initContainers:
    - name: prepare
      image: docker.io/library/busybox:1.37
      command: ["sh", "-ec", "echo ready > /site/index.html"]
      volumeMounts:
        - {name: site, mountPath: /site}
    - name: health
      restartPolicy: Always
      image: docker.io/library/busybox:1.37
      command: ["sh", "-ec", "echo started > /tmp/index.html && exec httpd -f -p 127.0.0.1:8081 -h /tmp"]
      startupProbe:
        exec: {command: ["wget", "-qO-", "http://127.0.0.1:8081/"]}
        periodSeconds: 2
  containers:
    - name: web
      image: docker.io/library/nginx:1.27-alpine
      ports:
        - {name: web, containerPort: 80, protocol: TCP}
      volumeMounts:
        - {name: site, mountPath: /usr/share/nginx/html, readOnly: true}
      readinessProbe:
        httpGet: {path: /, port: web}
        periodSeconds: 5
      resources:
        requests: {cpu: 100m, memory: 64Mi}
        limits: {cpu: 500m, memory: 256Mi}
    - name: reporter
      image: docker.io/library/busybox:1.37
      command:
        - sh
        - -ec
        - |
          while true; do
            wget -qO- http://127.0.0.1:8081/ > /site/status.tmp &&
              mv /site/status.tmp /site/status.txt
            sleep 10
          done
      volumeMounts:
        - {name: site, mountPath: /site}
```

使用 `kubectl get nodes.agentuse.net -n default` 明确指定 API 组。AgentUse Node 按 Namespace 访问，Kubernetes 核心 Node 是集群级资源。普通 apply 支持创建与更新受管规格，首期不支持 Watch。使用云端容器时改用 `providerRef` 和 `region`，指定匹配的提供商和资源类型，不虚构父节点。运行目标创建后固定。跨位置部署创建新节点。

### Docker 和 Podman 的容器组

**一个容器组占用一个 Node。** 在 `worker-01` 上创建 `pr-17` 后，列表只增加一个子节点。详情的「容器」页按初始化、常驻辅助和应用三类展示成员、镜像、状态、重启次数和日志。`prepare` 写入首页，`health` 只在组内提供 HTTP 服务。`reporter` 每 10 秒通过 `localhost` 读取它并更新共享卷，`web` 只读挂载该卷。两个应用可以同时启动。入口只引用 `pr-17/web`，可访问 `/` 和 `/status.txt`。在同样授权并具备相应能力的宿主上，新建时换成 `provider: podman` 即可复用整份规格。

沿用 Kubernetes [Pod 生命周期](https://kubernetes.io/zh-cn/docs/concepts/workloads/pods/pod-lifecycle/)、[初始化容器](https://kubernetes.io/zh-cn/docs/concepts/workloads/pods/init-containers/)和[原生 Sidecar](https://kubernetes.io/zh-cn/docs/concepts/workloads/pods/sidecar-containers/) 的核心语义。由宿主节点的 Client 执行编排，无需 Kubernetes 集群。资源仍为 `agentuse.net/v1` 的 `Node`，`parentRef`、授权、期限和入口由 AgentUse 管理。

| 字段 | 约束 |
| --- | --- |
| `spec.containers[]` | 至少一个应用。单容器也使用该数组。两个数组中的成员名在组内唯一。每个成员独立声明 `image`、`command`、`args`、`env`、`workingDir`、`resources`、`volumeMounts` 和 `securityContext`。本地容器组不接受顶层 `image`、`resources` 或 `ports` |
| `spec.initContainers[]` | 按声明顺序启动。普通初始化容器须成功退出，不接受探针、生命周期钩子和端口声明。仅 `restartPolicy: Always` 表示常驻 Sidecar，可配置探针、端口和挂载 |
| `spec.volumes[]` | 首期支持 `emptyDir`。每个卷名唯一，挂载必须引用已声明卷，成员可指定 `readOnly`。同一运行代次内成员重启保留内容，整组销毁后清理。容器根文件系统和 PID 默认独立 |
| `containers[].ports[]` 与 Sidecar 端口 | 共用网络命名空间、IP 和 `localhost`。具名端口汇总为 `v2_node_ports`，名称及 `(protocol, containerPort)` 分别在组内唯一，默认协议 `TCP`。同主机不同组可复用端口。首期入口只发布 HTTP over TCP。未声明的内部监听不发布，拒绝容器级 `hostPort` |
| `spec.restartPolicy` | 默认 `Always`。`OnFailure` 仅在失败时重试，`Never` 不重试。常驻 Sidecar 在组工作期间独立重启。禁止成员自行延长节点 TTL |

每个成员的启动命令按镜像的入口和默认参数解析。`command` 覆盖入口，`args` 覆盖参数，执行 Shell 脚本时显式指定解释器。卷在组启动时为空，挂载时禁用镜像目录自动复制。容器组内共享信任边界，跨用户隔离需要独立节点。首期不提供临时调试容器、持久卷或 Kubernetes 调度器。

#### 启动、重启和停止

1. **准备。** 在创建资源前逐项校验驱动能力、镜像、挂载、端口、资源和安全策略。不支持的字段返回 `422` 和字段路径。按 CPU、内存分别核算请求量。应用阶段取全部应用与全部常驻 Sidecar 之和，每个初始化阶段取当前成员与此前常驻 Sidecar 之和，按各阶段峰值加上运行时开销预留。缺省值由工作区策略补齐。按成员执行 `limits`，宿主无法执行所需限制时拒绝部署。
2. **初始化。** 建立共享网络和卷，依次启动 `initContainers`。普通初始化失败时按组策略退避重试，`Never` 直接进入 `Failed`。常驻 Sidecar 进程启动后可继续下一项，配置 `startupProbe` 时须先通过。其 `readinessProbe` 参与全组就绪判定。所有启动条件满足后并行启动应用，应用间无顺序保证。
3. **运行。** 支持 `exec`、`httpGet`、`tcpSocket` 探针。启动探针通过前不执行存活和就绪探针。启动或存活探针连续失败达到阈值后终止该成员并按策略处理。就绪失败只暂停流量。所有应用和常驻 Sidecar 都就绪才置 `Ready=True`。成员重试采用有上限的指数退避，保留网络、共享卷和已完成的初始化结果。以节点 UID、运行代次、成员名和尝试号记录执行结果，重连先核对运行时。初始化可能重放，脚本须幂等。
4. **结束。** 所有应用结束且无需重试时，按应用退出结果判定 `Succeeded` 或 `Failed`，常驻 Sidecar 不阻止完成。主动停止、替换或到期时先隔离入口并禁止重启，再终止应用，最后按声明逆序停止常驻 Sidecar。整组共用 `terminationGracePeriodSeconds`（默认 30 秒），超时强制终止并回收网络和卷。期限到达后不再接收流量。沙箱丢失或整组重建时切换运行代次，从头初始化。

#### 两种运行时如何落地

| 驱动 | 运行时对象和职责 |
| --- | --- |
| [Docker Engine](https://docs.docker.com/engine/network/#container-networks) | Client 创建独立的基础容器持有网络命名空间和回环映射。成员通过 `NetworkMode=container:<sandbox-id>` 加入，在各成员上分别挂载共享卷。端口只在基础容器上发布。最后移除基础容器 |
| [Podman](https://docs.podman.io/en/latest/markdown/podman-pod-create.1.html) | Client 创建原生 Pod，在 Pod 上配置网络共享、infra 容器及回环映射。按顺序单独创建、启动和观察成员，避免一次性启动整个 Pod 跳过初始化门槛。最后移除 Pod |

两个驱动统一由 Client 管理探针、初始化进度、退出策略和清理，关闭运行时自动重启，避免两个控制器同时拉起成员。基础容器不进入业务容器列表。Rootless 模式需验证网络、用户映射、卷权限及 cgroup 能力。禁止静默退回特权模式。首期云驱动仍按各自的单应用约束校验，无法表达整组语义时拒绝创建，不能只运行第一个容器。

### 镜像和运行位置

镜像使用 OCI 引用，可指定标签或 `@sha256:…`。在目标位置解析并校验平台和摘要，记录请求引用、平台与实际拉取的摘要。宿主节点由 Client 通过 Docker 或 Podman 逐个拉取并固定成员镜像，云端由对应服务使用拉取身份获取镜像。Server 不搬运镜像层。可变标签在首次部署时固定，重试和重新启动复用摘要。显式更新镜像或请求重新解析时才采用新摘要。

首期选择下列托管服务。它们都能启动容器，网络和停止语义各不相同。

| 位置 | 创建与停止 | 内部地址和运行限制 |
| --- | --- | --- |
| 父节点 / Docker、Podman | Client 按上文编排一组容器。停止时按依赖顺序回收 | 每个可发布端口在组级分配独立的 `127.0.0.1` 临时端口，Client 核验实际映射 |
| 阿里云 ECI | 创建一个弹性容器组。停止时删除组，等待释放 | 记录容器组私网 IP 和声明端口。支持多端口，不分配公网 IP |
| AWS ECS Fargate | 注册受管任务定义，启动一个独立 Task。停止时 StopTask，回收本服务创建且不再使用的定义修订 | 在 `awsvpc` 下访问任务 ENI 私网 IP 和声明端口。安全组默认拒绝外部访问。支持多端口 |
| GCP Cloud Run Service | 创建受 IAM 保护的服务，限制扩缩容。停止时删除并等待完成，重启按已存规格重建 | 仅支持一个 HTTP 应用监听端口。应用须监听 `0.0.0.0:$PORT`。记录服务 HTTPS 地址，默认拒绝匿名调用。缩容到零仍属于可服务状态 |

Cloud Run 的一个节点代表一项逻辑服务，平台可能更换底层容器。需要多个监听端口或常驻进程的应用应选择其他位置。首期托管容器只支持无状态应用，重建不会保留容器可写层。没有声明端口的后台任务仅允许在支持它的位置运行。

云端容器需分开配置创建资源、拉取镜像、运行应用和调用服务的权限。工作负载不继承管理凭据。

`nodes.provider` 指明驱动，`spec.providerRef` 指向同一命名空间的供应商授权，`provider_id` 绑定稳定 UID。本地 Docker、Podman 无需云授权。

创建前检查宿主节点是否主动允许所选运行时、运行时版本、CPU 架构、仓库可用性、规格、端口能力、网络和配额。云端只接受该配置可用的镜像来源，不自动跨仓库复制。不能满足时明确拒绝，禁止自动改用其他区域、宿主节点或公开入口。宿主节点禁止特权容器、宿主网络、挂载 Docker 或 Podman Socket、任意宿主目录和透传宿主节点注册凭据。

## 6. 控制面和故障恢复

1. Server 根据当前用户或 Run 票据校验工作区、目标使用权和配额。在同一事务中保存期望规格、资源版本、带操作者快照的待处理操作，提交后才执行外部操作。创建响应携带 `Pending`，前端可以按需查询状态。
2. 后台工作者按节点领取有期限的执行锁。云端调用提供商 API。Client 端复用 `/api/client/ws` 发送带操作 ID、节点 UID、运行代次和规格摘要的命令，Client 回报阶段和实际端口映射。仅在有操作、状态变化或重新连接时同步，避免新增常驻轮询连接。
3. 提供商适配器提供能力查询、确保节点存在、查询实际状态和确保释放。以工作区、节点 UID 和运行代次生成外部标识，优先使用幂等令牌，再通过标签、确定性名称或已记录的外部 ID 找回资源。创建超时但结果不明时先查证，禁止直接重复创建。
4. `status` 报告 `phase`、`observedGeneration`、`runtimeRevision`、`conditions` 和端口就绪状态。`initContainerStatuses[]` 与 `containerStatuses[]` 按成员名记录镜像摘要、运行时 ID、`state`、`lastState`、`ready`、`started`、`restartCount`、退出码和原因。容器运行、应用就绪和外部可达分别由运行时、应用探测和入口服务报告。宿主节点失联或云 API 超时标记 `Unknown`，暂停新绑定，重连后核对实际状态并拒绝旧代次回报。
5. 修改镜像、启动参数、资源规格或端口声明可能需要替换容器。首期先撤销受影响的入口，再释放旧运行环境并启动新环境，允许短暂不可用。本地组内成员退出按上述策略恢复。整组进入终态后停止重试，重新启动需要显式操作。

### 与入口服务的契约

- **解析目标。** 端口名在节点内唯一，`(node_id, protocol, container_port)` 唯一。入口服务按工作区、节点名和端口名解析出节点 UID、端口 ID、运行代次、协议及就绪状态。仅可信驱动可读取内部地址。外部请求不能指定上游 IP。删除后同名重建必须生成新 ID。
- **绑定。** 在同一事务内校验目标未进入停止、替换或删除流程，记录入口与目标的关联。入口驱动执行前后复核运行代次。过期回报只用于清理旧资源，不得激活新路由。节点的运行记录只存容器内部目标，对外地址和监听器归入口服务管理。
- **撤销。** 整组停止、过期、重启、替换或删除前，节点服务先封锁新绑定，持久化撤销关联入口的操作。入口服务关闭各自的路径并回报结果。主动替换须等待旧路径隔离。整组意外退出或强制停止时优先停止工作负载，阻止地址被旧路由复用。未确认的外部清理继续追踪。重新启动后需显式重新开启入口。
- **独立期限。** 入口不能晚于临时节点的截止时间。关闭入口只撤销该条路径，云资源可能继续计费。Server 重启、重连和重复提交不续期。重置某条连接时撤销它的凭据和依赖该连接的入口，其他连接及节点本身继续保留。

受管资源销毁时先标记 `Deleting`，运行资源和入口均确认回收后才移除活动记录。失败时保留外部 ID 与配额，退避重试并告警。紧急撤销立即断开控制通道，离线容器列入待核查清单，Client 本地执行期限。云端失联不代表已停止计费。

## 7. 节点 API

节点 API 使用[云原生操作平面](../cloudNativeControlPlane/readme.md)的 `/apis/agentuse.net/v1/namespaces/{namespace}` 前缀。

| 操作 | 方法与路径 |
| --- | --- |
| 云资源发现和导入 | `GET /providers` · `GET /providers/{name}/inventory` · `POST /providers/{name}/discover` · `POST /providers/{name}/import` |
| 节点管理 | `GET/POST /nodes`、`GET/PUT/PATCH/DELETE /nodes/{name}`。删除观察节点仅解除关联 |
| 直接子节点、组件与连接 | `GET /nodes?parentRef={name}`、`GET /nodes/{name}/components`、`GET/POST /nodes/{name}/connections` |
| 全部后代、指定层、深度上限 | `GET /nodes?ancestorRef={name}`，可选 `depth=2` 或 `maxDepth=3`（互斥，正整数）。不包含起点 |
| 祖先路径 | `GET /nodes/{name}/ancestors`，从根到直接宿主，过滤不可见节点 |
| 重置指定连接 | `POST /nodes/{name}/connections/{connection}/reset` · `DELETE /nodes/{name}/connections/{connection}` |
| 状态、事件、日志、执行器和端口 | `GET /nodes/{name}/{status,events,logs,harnesses,ports}`，每次选择一个子资源 |
| 容器与分容器日志 | `GET /nodes/{name}/containers`、`GET /nodes/{name}/logs?container=web`。多成员须指定名称，当前只读取本地容器最近 500 行，最多 128 KiB |
| 受管生命周期 | `POST /nodes/{name}/{start,stop,restart,renew}`。异步操作返回 `202` 与操作 ID，按 `Idempotency-Key` 去重 |
| 共享与入口 | `GET/PUT /nodes/{name}/access`、`GET /ingresses?nodeRef={name}` （规划） |

## 8. 迁移和验收

新安装从空库创建节点表。旧版 v2 预览表不做原地升级。验收覆盖同一 SN 跨 namespace 登记、重复提交、过期、重置、越权绑定和事务回滚。

Docker 与 Podman 均需验证初始化失败阻断应用、Sidecar 启动门槛及逆序停止、共享卷与回环通信、同组端口冲突、跨组复用、单成员重启、重连去重、分容器日志、整组到期清理和不支持字段的拒绝行为。

拓扑验收覆盖自身行、跨层读写、子树移动与回滚、闭包重建、跨空间过滤、默认阻止销毁和显式级联。
