# nodeService · 节点服务

[English](readme.en.md)

**Node 是工作区内可独立管理的运行环境。** 一台主机、云虚拟机或一组共享网络与生命周期的容器都可以是一个节点。能否在它上面再创建节点，取决于运行能力、资源和授权。

[节点服务](../../../server/internal/service/node/service.go)负责节点树、权限、Client 关联和[异步操作](../../../server/internal/service/node/lifecycle.go)。[客户端服务](../clientService/readme.md)验证 Client 公钥签名，提供执行框架和现有的端口预览。[操作服务](../operationService/readme.md)按资源 UID 记录发起人、AI 所属 Run 和协调者、执行者对话。

从 `/{namespace}/node` 浏览节点、筛选并保存视图。选中节点可查看和绑定 Client。在 `/{namespace}/node/clients` 管理登记、凭据、执行器和端口。节点可以没有 Client，登记资源沿用 API 名 `devices`，登记表为 `v2_clients`。

### 一台主机、两份登记

假设同一台主机向两个 Server 上报。主机只运行一个 Client。`~/.agentuse/setting.yaml` 中的 `profiles: [work, lab]` 选中两份文件，各自的登记在所在 namespace 内绑定节点。

| 本机 Profile | Server / namespace | Client 登记 | 绑定的 Node |
| --- | --- | --- | --- |
| `profiles/work.yaml` | `work.example.com / default` | `dev_a` | `worker-01` |
| `profiles/lab.yaml` | `lab.example.com / research` | `dev_b` | `runner-02` |

每个 Server 只管理自己的登记和节点。绑定时，把该 Server 的 `client-id` 作为 `deviceID` 提交，关联保存在 `v2_clients.node_id`。云清单已导入主机时直接绑定已有节点。Profile 名仅供本机选择连接，改名不改变绑定。将 `profiles` 改为 `[work]` 并重启后，lab 的连接下线，登记和节点仍保留。

两条连接共用主机的执行容量。将同一主机接入多个 Server 前，应确认各方都有权在这台主机上执行任务。文件布局、密钥和注册流程见[客户端服务](../clientService/readme.md)。下文的 `node.cloudProfiles` 由 Server 用于访问云厂商 API，与本机 Client 的 Profile 分开配置。

### 先跑通一台主机

1. 升级 Server 和 Client。在有权调用本机容器引擎的账号下启动 Client，按需设置 `AGENTUSE_NODE_RUNTIMES=docker`、`podman` 或 `docker,podman`。默认关闭。只在信任该 Server 和节点管理者的主机启用。设备账号可运行用户指定的镜像，建议使用隔离的非特权引擎。
2. 在「节点」新建 `worker-01`，保留默认观察模式，绑定本人已登记的 Client。也可以先同步云清单再绑定到导入的 VM，避免手工重复创建。API 绑定使用 `POST /nodes/worker-01/connections`，正文为 `{"deviceID":"dev_…"}`，填写原始登记 ID。
3. 在该节点上新建子节点，检查镜像与端口后提交。也可以将第 5 节示例保存成 `pr-17.yaml`，执行 `kubectl apply -n default -f pr-17.yaml`。用 `kubectl get nodes.agentuse.net -n default` 查看结果。节点页可查看操作、启停和续期。容器端口只映射到宿主回环地址的动态端口。
4. 临时节点默认运行 120 分钟。`POST /nodes/pr-17/renew` 可带 `{"ttlMinutes":30}`，从受理时重新计时。零表示永久，AI 必须使用有限期限。到期后停止并保留规格。断线期间 Server 保留回收请求，Client 进程仍在时也执行本地计时。Client 进程退出后需重新连接才能确认清理。

Server 默认拒绝 Run 票据管理节点。确认允许运行中的智能体在本人绑定的执行设备上创建临时容器后，再设置 `AGENTUSE_NODE_AGENT_ACTIONS=1`。票据可用 POST 创建受管子节点，执行对话及其协调者在同一设备上可启停、重启或续期该节点。票据不能管理授权、云配置、设备绑定或删除节点。

### 云配置

Server 设置 `AGENTUSE_NODE_CLOUD_DRIVER` 为随仓库提供的 [provider.py](../../../deploy/node/provider.py) 的绝对路径。部署时保留执行权限，安装 Python 3 和所用的 `aliyun`、`aws` 或 `gcloud` 命令。使用 Server 运行账号预先配置 CLI 身份。`node.cloudProfiles` 存储 JSON 数组，未配置时读取 `AGENTUSE_NODE_CLOUD_PROFILES`。`owner` 取用户 ID。示例仅展示结构，替换为实际值后再同步。

```json
[{"name":"dev","namespace":"default","owner":"user-id","provider":"aws","account":"123456789012","region":"us-east-1","credentialRef":"dev-profile","options":{"cluster":"dev","subnet":"subnet-xxx","securityGroup":"sg-xxx","executionRole":"arn:aws:iam::123456789012:role/ecsTaskExecutionRole"}}]
```

`POST /cloudprofiles/dev/sync` 只导入 VM，重复同步按账号、作用域和外部 ID 更新，不删除本次缺失项。另建云负载时指定 `cloudProfileRef`，省略 `parentRef`。三个云平台都使用 `type: container`，阿里云需要 `options.vSwitch` 和 `securityGroup`。GCP 账号填项目 ID，凭据引用填 gcloud 账号，`options.serviceAccount` 指定服务身份，仅允许一个 TCP 端口。云端每个节点接受一个应用的名称、镜像和端口。部署可能计费。清理完成前不要删除或改指云配置。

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
| [clientService](../clientService/readme.md) | 管理 Client 登记、密钥认证、心跳和执行框架 | `v2_clients.node_id` 可空。一个节点可有多条独立登记，重置其中一条不影响其余登记 |
| [ingressService](../ingressService/readme.md) | 管理代理、直连和云入口的授权、地址及期限 | `node_id + port_id` 指向目标。声明端口后仍需显式创建入口 |

## 2. 四张表如何分工

| 已建表 | 职责和约束 |
| --- | --- |
| [`nodes`](../../../server/internal/database/models/nodes.go) | 工作区、名称、所有者、父节点、驱动、外部身份、规格、运行状态、组件、容器和端口 |
| [`node_closure`](../../../server/internal/database/models/nodes.go) | 祖先、后代及相对深度，支持整棵子树和反向路径查询 |
| [`ingresses`](../../../server/internal/database/models/ingresses.go) | 每条访问路径一行，按节点和端口 ID 绑定，保存当前监听、租约和到期时间 |
| [`operations`](../operationService/readme.md) | 操作服务按资源类型和 UID 记录动作、发起者、对话和结果 |

独立查询后代、按期限回收入口、按会话追溯操作，都有对应的索引。组件、容器和端口随节点一起读写，保存在节点的 JSON 字段中。已有的设备、配置、权限、文件和指标服务继续复用。

### 节点字段速查

| 字段 | 写入时机与用途 |
| --- | --- |
| `namespace`、`name`、`owner` | 一个节点属于一个 namespace，名称在该空间内唯一。`nodes.id` 对应不可变的 `metadata.uid` |
| `type`、`provider`、`cloud_profile_ref` | 资源形态与管理驱动分开。云配置引用由配置服务解析，本地 Docker、Podman 留空 |
| `external_identity`、`identity_hash` | 核验后存一份主身份，按工作区去重。未核验时散列为 NULL |
| `spec`、`generation` | 用户期望的运行规格及其版本，包含镜像、初始化容器、应用和卷 |
| [`status`](../../../server/internal/database/models/node_status.go) | JSON 保存运行代次、执行端 ID、待处理操作、重试时间及运行端回报。`status.runtimeRevision` 在新一轮启动或整组重启时递增，续期、重试和停止沿用原值 |
| `ttl_minutes`、`expires_at` | 受管容器默认运行 120 分钟。Server 从启动或续期请求入队时计算到期时间（Unix 秒），按索引查找到期节点并请求停止。永久运行或未设置期限时 `expires_at` 为空 |
| `components`、`containers` | 前者记录每份 Server 或 Client 安装，后者记录组内成员的当前和上次状态。完整日志走[文件服务](../fileService/readme.md) |
| [`ports`](../../../server/internal/database/models/node_ports.go) | 从规格汇总具名端口，保留稳定 ID 和就绪状态。写入时检查节点版本或锁定节点，校验 ID、名称及协议端口组合，拒绝移除仍有入口引用的端口 |

例如，10:00 请求启动一个运行 120 分钟的容器组，运行代次为 1，到期时间为 12:00。11:00 续期 120 分钟后，到期时间改为 13:00，代次仍为 1。整组重启后代次变为 2，Client 拒绝迟到的第 1 代命令。Docker 和 Podman 的 Client 还会按同一到期时间设置本地清理计时器。

v2 迁移 `0003_node_status` 和 v1 导入都将节点原有的 `runtime` 和 `runtime_revision` 合并到 `status`。API 仍返回 `status.runtimeRevision`。入口保存的目标代次快照独立保留。

`resource_metadata` 使用 `nodes.id`。授权复用[权限服务](../permissionService/readme.md)，分别控制查看、执行、创建子节点、管理生命周期和发布入口。采样交给[指标服务](../metricService/readme.md)，避免按连接重复累计。

### 一次操作，一条记录

节点操作以 `node` 和节点 UID 为目标。入口操作以 `ingress` 和入口 UID 为目标，原节点、端口及运行代次保留在请求快照中。子对话 C 开启、父对话 P 关闭分别记录两行，均可按协调者对话 P 查询。详见[操作服务](../operationService/readme.md)。

## 3. 发现节点与绑定 Client

| `type` | `provider` 示例 | 一个节点代表什么 |
| --- | --- | --- |
| `machine` | `manual`、`aliyun`、`aws`、`gcp`、`kvm` | 一台物理机或虚拟机，包括 ECS、EC2 和 Compute Engine 实例 |
| `container` | `docker`、`podman`、`aliyun`、`aws`、`gcp` | 一个本地容器组、ECI 容器组、Fargate 任务或 Cloud Run 工作负载 |

`type` 只允许这两个值。Client 无需判断主机是否虚拟化。`provider` 决定如何管理负载。本地容器组支持多个容器和初始化容器，云端目前每个节点支持一个应用容器。

绑定 Client 时，设备所有者可以用[设备序列号（SN）](../clientService/readme.md)核对机器。绑定后，节点管理者可以从 `status.sn` 查看最近一次连接中可用的设备序列号。容器的 `container:<设备 UID>` 标识一条登记，不代表宿主机或节点。机器 SN 可能缺失，多台虚拟机也可能共用一个值，因此只用于核对，不参与认证或自动合并。云端发现可早于 Client 安装，`identity_hash` 的计算不依赖 SN。

在同一工作区内，先按已核验的外部身份找节点。云 API 负责电源、区域和云规格，Client 负责本地采样、组件和执行能力。每个来源独立记录观测时间。一次同步失败只标记数据过时。

| 场景 | 处理规则 |
| --- | --- |
| 云端先发现 | 从主机详情生成一次性登记命令，核验 Client 凭据与目标后绑定已有节点 |
| Client 先登记 | 先登记本地节点。通过云端核验或管理员确认后补充外部身份。SN、指纹、主机名只供核对 |
| 多个云配置并发发现 | 在事务中按 `(namespace, identity_hash)` 查询并复用已有节点，唯一约束防止重复写入 |
| 两个已有节点声称同一身份 | 暂停自动接管，人工核实后迁移关联，审计记录保留原 UID。重新校验入口和权限 |
| 同一主机接入不同工作区 | 每个 namespace 独立管理 Node 和 Client 登记。本机 Client 统一分配物理容量 |

Server 为节点生成不可变 UID。云端唯一键使用提供商、账号或项目、资源作用域（区域或可用区）、资源类型和规范外部 ID。多个云配置发现同一资源时复用 UID。本地资源使用宿主节点 UID、运行时身份和外部资源 ID。Podman 按 Pod ID 发现，受管 Docker 组按核验过的节点 UID、运行代次和基础容器 ID 归组。成员 ID 只标识一次容器执行。无归组证明的独立容器按单成员节点导入。镜像名、IP、端口和可复用名称不参与唯一键。

### 如何判断能否执行任务

`nodes.components` 记录该节点上每一份 AgentUse Server 或 Client 安装及其进程状态。同一节点可有多个同类组件。普通进程不额外生成节点。在容器组中，组件归属该节点，`containerName` 标识实际安装位置。宿主机只记录承载关系。

`status.components` 分别报告 Server、Client 的安装状态、运行状态、版本、来源和最近观测时间。安装与运行采用 `True / False / Unknown` 三态。可信本机探测或经验证的组件上报才能确认存在或缺失。仅发现云主机、观测已过期、权限不足时显示未知。`connected` 属于连接，同一 Client 可以对不同工作区呈现不同在线状态。

```yaml
apiVersion: agentuse.net/v1
kind: Node
metadata:
  namespace: default
  name: worker-01
spec:
  type: machine
  provider: aliyun
  management: observed
status:
  phase: Running
  components:
    - {id: server-1, kind: server, installed: "True", running: "True", version: v0.4.1, source: localProbe, observedAt: "2026-12-16T10:00:00Z"}
    - {id: client-1, kind: client, installed: "True", running: "True", version: v0.4.1, source: heartbeat, observedAt: "2026-12-16T10:00:00Z"}
  connections:
    - {deviceID: dev-example, connected: true}
  capabilities:
    docker: true
    podman: true
    kvm: true
    harnesses: [codex, claudecode]
```

以上为查询结果示意。`status` 由服务端生成，不能通过 apply 自报能力。节点详情展示承载树、创建来源、组件、连接、执行框架、指标、端口和入口。智能体的管理者和执行者选择 **Node + Harness**。派发前解析本空间的有效连接并核验安装、授权和容量。多个安装同名时按安装 ID 选择，Run 固定节点 UID、连接 ID 和安装 ID。工作负载可用、Client 在线、执行器可用和入口可达是四个独立信号。

## 4. 查询层级与删除节点

`parent_node_id` 只表示实际承载关系，一个节点最多有一个直接父节点。`created_by_node_id`、`created_by_run_id`、`conversation_id` 和 `parent_conversation_id` 记录谁发起了创建。没有可验证宿主信息的云资源可以作为根节点。未知来源留空。

```text
worker-01  (Aliyun ECS · Client)
├── pr-17  (Docker)
└── build-vm  (KVM · Client)
    └── runner  (Podman)
```

例如，笔记本 A 调用云 API 创建 `worker-01`，只记录 A 是创建来源。若 另一个进程通过宿主 Docker Socket 启动容器，实际承载者仍为 `worker-01`。只有独立的嵌套运行时才会形成下一层。默认禁止透传宿主 Socket 和特权，嵌套虚拟化需单独配置并授权。

父子节点必须在同一个工作区。写入时锁定相关节点，拒绝自引用和环。按层校验宿主容量与工作区配额，汇总资源用量时避免重复统计。父节点关机后，失联子节点标记为未知并暂停入口。

### 一条查询取回后代

`nodes.parent_node_id` 是承载关系的唯一事实来源。`node_closure` 保存可重建的祖先路径，主键为 `(ancestor_id, descendant_id)`。自身行深度为 0，直接子节点为 1，孙节点为 2。没有固定的层数上限。示例中 `worker-01 → build-vm → runner` 产生六行。

| ancestor_id | descendant_id | depth |
| --- | --- | --- |
| worker-01 | worker-01 | 0 |
| build-vm | build-vm | 0 |
| runner | runner | 0 |
| worker-01 | build-vm | 1 |
| build-vm | runner | 1 |
| worker-01 | runner | 2 |

上表用名称代指内部 ID。`node_closure_down` 索引按祖先、深度、后代排列，`node_closure_up` 按后代、深度、祖先排列。先在当前工作区解析获准的起点，按以下方式一次查询后代。结果还要按调用者的节点读取权限过滤后再分页，路径不授予访问权。

```sql
SELECT n.id, n.name, n.phase, c.depth
FROM node_closure c
JOIN nodes n ON n.id = c.descendant_id
WHERE c.ancestor_id = ? AND n.namespace = ? AND c.depth > 0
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

使用 `kubectl get nodes.agentuse.net -n default` 明确指定 API 组。AgentUse Node 按 Namespace 访问，Kubernetes 核心 Node 是集群级资源。普通 apply 支持创建与更新受管规格，首期不支持 Watch。使用云端容器时改用 `cloudProfileRef`，指定匹配的提供商和资源类型，不虚构父节点。运行目标创建后固定。跨位置部署创建新节点。

### Docker 和 Podman 的容器组

**一个容器组占用一个 Node。** 在 `worker-01` 上创建 `pr-17` 后，列表只增加一个子节点。详情的「容器」页按初始化、常驻辅助和应用三类展示成员、镜像、状态、重启次数和日志。`prepare` 写入首页，`health` 只在组内提供 HTTP 服务。`reporter` 每 10 秒通过 `localhost` 读取它并更新共享卷，`web` 只读挂载该卷。两个应用可以同时启动。入口只引用 `pr-17/web`，可访问 `/` 和 `/status.txt`。在同样授权并具备相应能力的宿主上，新建时换成 `provider: podman` 即可复用整份规格。

沿用 Kubernetes [Pod 生命周期](https://kubernetes.io/zh-cn/docs/concepts/workloads/pods/pod-lifecycle/)、[初始化容器](https://kubernetes.io/zh-cn/docs/concepts/workloads/pods/init-containers/)和[原生 Sidecar](https://kubernetes.io/zh-cn/docs/concepts/workloads/pods/sidecar-containers/) 的核心语义。由宿主节点的 Client 执行编排，无需 Kubernetes 集群。资源仍为 `agentuse.net/v1` 的 `Node`，`parentRef`、授权、期限和入口由 AgentUse 管理。

| 字段 | 约束 |
| --- | --- |
| `spec.containers[]` | 至少一个应用。单容器也使用该数组。两个数组中的成员名在组内唯一。每个成员独立声明 `image`、`command`、`args`、`env`、`workingDir`、`resources`、`volumeMounts` 和 `securityContext`。本地容器组不接受顶层 `image`、`resources` 或 `ports` |
| `spec.initContainers[]` | 按声明顺序启动。普通初始化容器须成功退出，不接受探针、生命周期钩子和端口声明。仅 `restartPolicy: Always` 表示常驻 Sidecar，可配置探针、端口和挂载 |
| `spec.volumes[]` | 首期支持 `emptyDir`。每个卷名唯一，挂载必须引用已声明卷，成员可指定 `readOnly`。同一运行代次内成员重启保留内容，整组销毁后清理。容器根文件系统和 PID 默认独立 |
| `containers[].ports[]` 与 Sidecar 端口 | 共用网络命名空间、IP 和 `localhost`。具名端口汇总为 `nodes.ports`，名称及 `(protocol, containerPort)` 分别在组内唯一，默认协议 `TCP`。同主机不同组可复用端口。首期入口只发布 HTTP over TCP。未声明的内部监听不发布，拒绝容器级 `hostPort` |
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

[配置服务](../settingService/readme.md) 管理云配置。每个配置固定工作区、提供商、账号或项目、区域、网络、仓库策略、凭据引用、配额和允许的使用者。阿里云指定交换机和安全组，AWS 指定集群、子网、安全组和任务执行角色，GCP 指定项目、区域、入口策略和调用身份。凭据优先使用短期身份，区分创建资源、拉取镜像、应用运行和调用服务四种权限。节点、YAML、事件和日志只保存引用，应用默认不继承管理凭据。

`nodes.provider` 直接标识驱动。云节点可用 `spec.cloudProfileRef` 引用 `settingService` 的 `node.cloudProfiles` 配置项，节点仅存 `cloud_profile_ref`。本地 Docker、Podman 无需配置。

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
| 云清单同步 | `GET /cloudprofiles`、`POST /cloudprofiles/{name}/sync` |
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

v2 在独立表中保留节点、层级和入口。v1 需先升级到 `0013_operations`。见[迁移说明](../../server/database.md#结构版本)。

后续接入时先核验已有登记对应的节点身份，再绑定设备，原有执行器记录继续使用，保留历史设备 ID、凭据代次、会话、Run 和智能体版本的可追溯关系。经核验后合并重复节点。历史执行记录保留当时的身份，界面通过映射定位节点。已存在的设备不会自动获得 Docker、Podman 或云资源控制权。旧端口按[入口迁移方案](../ingressService/readme.md)重新授权。

验收覆盖云清单与 Client 先后及并发接入、相同 SN 的不同虚拟机、跨空间权限隔离、同机多连接单独重置、Server 和 Client 同时运行、多层嵌套与防环、父节点离线、云资源清理失败和同名节点重建后旧入口失效。

Docker 与 Podman 均需验证初始化失败阻断应用、Sidecar 启动门槛及逆序停止、共享卷与回环通信、同组端口冲突、跨组复用、单成员重启、重连去重、分容器日志、整组到期清理和不支持字段的拒绝行为。

拓扑验收覆盖自身行、跨层读写、子树移动与回滚、闭包重建、跨空间过滤、默认阻止销毁和显式级联。
