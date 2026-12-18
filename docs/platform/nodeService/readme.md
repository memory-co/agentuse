# nodeService · 节点服务

[English](readme.en.md)

> **设计草案。** [迁移 0011](../../../server/internal/database/0011_nodes_ingresses.go) 已建立表结构，节点 API、拓扑维护和运行时编排尚未接入。Client 认证和执行仍由[设备认证服务](../deviceService/readme.md)负责。

**一个实际运行环境对应一个 Node。** 云 API 发现一台阿里云 ECS，随后这台机器安装 AgentUse Client，平台应在同一个节点上补充组件和连接。这台机器上每个独立的 Docker 或 Podman 容器组对应一个子节点。组内多个容器共享节点身份、网络和生命周期。节点可以同时运行 AgentUse Server 和 Client，也可以两者都不运行。

[![云清单和 Client 登记合并到同一台虚拟机，节点可以逐层承载子节点，入口引用具体节点的端口。](./architecture.svg)](./architecture.svg)

## 1. 节点、组件和连接

AgentUse 的 Node 可以表示主机，也可以表示工作负载。允许继续创建子节点取决于该节点的实际运行能力、资源和授权。树的叶子和根使用相同的资源模型。

| `type` | `provider` 示例 | 一个节点代表什么 |
| --- | --- | --- |
| `physical` | `local` | 一台实体服务器或个人电脑 |
| `vm` | `aliyun`、`aws`、`gcp`、`kvm` | 一台 ECS、EC2、Compute Engine 虚拟机或本地虚拟机 |
| `container` | `docker`、`podman`、`aliyun`、`aws` | 一个本地容器组（支持多容器）、ECI 容器组或 Fargate Task。首期云端每组或任务限一个应用容器 |
| `service` | `gcp` | 一个 Cloud Run 服务。提供商可自行替换或缩放副本，服务身份保持稳定 |

- **Node** 保存计算资源身份、归属、规格、运行状态和可用能力。`type` 描述资源形态，`provider` 与外部资源类型共同确定管理驱动。云端资源即使没有安装 Client 也能被发现。
- **Component** 记录该节点上每一份 AgentUse Server 或 Client 安装及其进程状态。同一节点可有多个同类组件。普通进程不额外生成节点。在容器组中，组件归属该节点，`containerName` 标识实际安装位置。宿主机只记录承载关系。
- **Connection** 表示某个 Client 向特定 Server 和工作区登记的执行身份。一个 Client 可有多条连接，各自持有独立凭据、撤销状态和 WebSocket。同一机器的执行容量由本机 Client 统一分配，增加连接不增加物理容量。
- **Port** 仅声明节点内的应用端口。一个端口可有零到多个[访问入口](../ingressService/readme.md)，由用户选择代理、公网、内网或受支持的云入口。

## 2. 多来源发现与去重

以一台 ECS 为例，云清单给出账号、区域、资源类型和外部 ID。用户从这台主机的详情创建一次性登记命令。Client 完成凭据验证和目标绑定后，详情页同时显示云端开机状态、Client 连接、Harness 和资源曲线，列表仍只有一行。

1. **稳定身份。** Server 为节点生成不可变 UID。云端唯一键使用提供商、账号或项目、资源作用域（区域或可用区）、资源类型和规范外部 ID。多个云配置发现同一资源时复用 UID。本地资源使用宿主节点 UID、运行时身份和外部资源 ID。Podman 按 Pod ID 发现，受管 Docker 组按核验过的节点 UID、运行代次和基础容器 ID 归组。成员 ID 只标识一次容器执行。无归组证明的独立容器按单成员节点导入。镜像名、IP、端口和可复用名称不参与唯一键。
2. **处理先后顺序。** 云端先发现时，将新连接绑定到已有节点。Client 先接入时，先登记本地节点和公钥身份，再用经核验的云身份或管理员确认的绑定关联云资源。SN、机器指纹和主机名只提供候选线索。不能仅凭 Client 自报的云 ID 合并。并发发现依靠唯一约束与事务重读。
3. **冲突处理。** 两个已有 UID 指向同一目标时，暂停自动接管，展示来源与冲突。管理员核实后在事务中迁移关联，保留旧 UID 的历史映射和审计。重新检查授权并撤销需要重新绑定的入口。禁止把两侧权限直接取并集。
4. **隔离工作区。** 同一 Server 内使用一个底层 UID，通过 `node_workspaces` 映射各工作区下的名称和权限。API 只暴露当前工作区获准的投影、组件和连接。跨工作区匹配不会自动共享资源，其他空间的名称和成员不对外显示。不同 Server 各自维护身份库。
5. **区分状态来源。** 云 API 对电源、区域和云规格负责，Client 对本地采样、组件和执行能力负责。每个来源有独立的观测时间。云端显示运行中而 Client 离线时保留两种状态。某次同步失败或凭据失效仅标记数据过时，不能推断资源已删除。

## 3. 承载树与创建来源

`parent_node_id` 只表示实际承载关系，一个节点最多有一个直接父节点。`created_by_node_id`、`created_by_run_id`、`conversation_id` 和 `parent_conversation_id` 记录谁发起了创建。没有可验证宿主信息的云资源可以作为根节点。未知来源留空。

```text
worker-01  (Aliyun ECS · Client)
├── devbox  (Docker · Server + Client)
│   └── test-db  (Docker)
└── build-vm  (KVM · Client)
    └── runner  (Podman)
```

例如，笔记本 A 调用云 API 创建 `worker-01`，只记录 A 是创建来源。若 `devbox` 通过挂载的宿主 Docker Socket 启动容器，实际承载者仍为 `worker-01`。只有独立的嵌套运行时才会形成下一层。默认禁止透传宿主 Socket 和特权，嵌套虚拟化需单独配置并授权。

模型不设固定层数。写入时锁定相关节点并沿父链检查，拒绝自引用和环。查询按直接子节点分页，隐藏不可见祖先。资源分配逐层校验父节点剩余额度和工作区限额，监控聚合避免把宿主总用量和子节点用量重复相加。父子关系不传递控制权。存在回收范围外的子节点或其他空间依赖时默认阻止破坏性操作，返回冲突并要求先处理依赖。外部关机导致子节点失联时将其标为未知并暂停入口。

### 层级查询与删除策略

`nodes.parent_node_id` 是承载关系的唯一事实来源。`node_closure` 保存可重建的祖先路径，主键为 `(ancestor_id, descendant_id)`。自身行深度为 0，直接子节点为 1，孙节点为 2。没有固定的层数上限。示例中 `worker-01 → devbox → test-db` 产生六行。

| ancestor_id | descendant_id | depth |
| --- | --- | --- |
| worker-01 | worker-01 | 0 |
| devbox | devbox | 0 |
| test-db | test-db | 0 |
| worker-01 | devbox | 1 |
| devbox | test-db | 1 |
| worker-01 | test-db | 2 |

上表用名称代指内部 ID。`node_closure_down` 索引按祖先、深度、后代排列，`node_closure_up` 按后代、深度、祖先排列。先在当前工作区解析获准的起点，按以下方式一次查询后代。结果还要按调用者的节点读取权限过滤后再分页，路径不授予访问权。

```sql
SELECT w.id, w.name, n.phase, c.depth
FROM node_closure c
JOIN nodes n ON n.id = c.descendant_id
JOIN node_workspaces w ON w.node_id = n.id
WHERE c.ancestor_id = ? AND w.workspace_id = ? AND c.depth > 0
ORDER BY c.depth, c.descendant_id;
```

- **写入。** nodeService 在同一事务中锁定相关节点，写入父指针、自身行及父节点所有祖先到新节点的路径（深度加一）。移动子树前拒绝把自身或后代设为父节点。保留子树内部路径，替换跨边界的路径，新深度为祖先至新父节点的距离加一再加子树内距离。删除时清除相关路径。闭包表占用的行数为每个节点的祖先数加一后求和，链状树最坏为平方级。
- **默认保护。** `spec.management` 表示能否托管资源。子节点的 `spec.deletionPolicy` 默认为 `restrict`，宿主销毁前必须先处理该子节点。只有具备授权的受管子节点可显式选择 `cascade`。逐层预检权限、共享依赖和删除策略，先撤销入口，再从叶到根回收。任何一步未确认都保留记录和重试状态。删除工作区投影不销毁真实云主机。
- **派生所有者。** `metadata.ownerReferences` 是只读输出，不建通用关系表。`cascade` 子节点只返回管理工作区内直接宿主的 Node 引用，`restrict` 或根节点返回空列表。Ingress 始终返回本工作区目标 Node 的引用。引用使用 `node_workspaces.id` 作为 `uid`，包括 `apiVersion`、`kind`、`name`，`controller: false`、`blockOwnerDeletion: true`。跨空间不可见的宿主不输出，管理空间缺少宿主投影时拒绝设置级联。拒绝通过 apply 改写引用。首期不支持任意多所有者。
- **身份边界。** `deviceService` 管理 Client 登记、证书、实时连接和执行器。`node_connections.device_id` 关联已有登记，一个登记最多对应一个 Client 安装，同一安装可关联多个工作区登记。云发现的节点可以没有登记。重置凭据不会移除节点。删除登记时解除映射并撤销依赖该连接的路径，不自动删除云资源或其他登记。

## 4. 组件状态与执行

`status.components` 分别报告 Server、Client 的安装状态、运行状态、版本、来源和最近观测时间。安装与运行采用 `True / False / Unknown` 三态。可信本机探测或经验证的组件上报才能确认存在或缺失。仅发现云主机、观测已过期、权限不足时显示未知。`connected` 属于连接，同一 Client 可以对不同工作区呈现不同在线状态。

```yaml
apiVersion: agentuse.net/v1
kind: Node
metadata:
  namespace: default
  name: worker-01
spec:
  type: vm
  provider: aliyun
  management: observed
status:
  phase: Running
  components:
    - {id: server-1, kind: server, installed: "True", running: "True", version: v0.4.1, source: localProbe, observedAt: "2026-12-16T10:00:00Z"}
    - {id: client-1, kind: client, installed: "True", running: "True", version: v0.4.1, source: heartbeat, observedAt: "2026-12-16T10:00:00Z"}
  connections:
    - {componentRef: client-1, deviceID: dev-example, connected: true}
  capabilities:
    docker: true
    podman: true
    kvm: true
    harnesses: [codex, claudecode]
```

以上为查询结果示意。`status` 由服务端生成，不能通过 apply 自报能力。节点详情展示承载树、创建来源、组件、连接、执行框架、指标、端口和入口。智能体的管理者和执行者选择 **Node + Harness**。派发前解析本空间的有效连接并核验安装、授权和容量。多个安装同名时按安装 ID 选择，Run 固定节点 UID、连接 ID 和安装 ID。工作负载可用、Client 在线、执行器可用和入口可达是四个独立信号。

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

- `observed` 用于发现或登记的已有资源。默认只读云端生命周期，允许对独立授权的 Client 执行能力进行操作。移除登记或解除工作区关联不会销毁真实主机。主动接管必须单独核验云权限、真实身份、影响范围和授权，禁止用普通 apply 升级管理权。
- `managed` 用于平台创建或显式接管的资源。按驱动能力提供启停和回收。仅平台新建的临时容器或托管服务建议默认运行 120 分钟，自受理启动起算。已有主机、导入的 VM 和已登记设备不会自动获得销毁期限。AI 创建临时资源必须有策略允许的有限期限。停止临时工作负载保留规格，删除云主机须显式授权销毁。

### Docker 和 Podman 的容器组

**一个容器组占用一个 Node。** 在 `worker-01` 上创建 `pr-17` 后，列表只增加一个子节点。详情的「容器」页按初始化、常驻辅助和应用三类展示成员、镜像、状态、重启次数和日志。`prepare` 写入首页，`health` 只在组内提供 HTTP 服务。`reporter` 每 10 秒通过 `localhost` 读取它并更新共享卷，`web` 只读挂载该卷。两个应用可以同时启动。入口只引用 `pr-17/web`，可访问 `/` 和 `/status.txt`。在同样授权并具备相应能力的宿主上，新建时换成 `provider: podman` 即可复用整份规格。

沿用 Kubernetes [Pod 生命周期](https://kubernetes.io/zh-cn/docs/concepts/workloads/pods/pod-lifecycle/)、[初始化容器](https://kubernetes.io/zh-cn/docs/concepts/workloads/pods/init-containers/)和[原生 Sidecar](https://kubernetes.io/zh-cn/docs/concepts/workloads/pods/sidecar-containers/) 的核心语义。由宿主节点的 Client 执行编排，无需 Kubernetes 集群。资源仍为 `agentuse.net/v1` 的 `Node`，`parentRef`、授权、期限和入口由 AgentUse 管理。

| 字段 | 约束 |
| --- | --- |
| `spec.containers[]` | 至少一个应用。单容器也使用该数组。两个数组中的成员名在组内唯一。每个成员独立声明 `image`、`command`、`args`、`env`、`workingDir`、`resources`、`volumeMounts` 和 `securityContext`。本地容器组不接受顶层 `image`、`resources` 或 `ports` |
| `spec.initContainers[]` | 按声明顺序启动。普通初始化容器须成功退出，不接受探针、生命周期钩子和端口声明。仅 `restartPolicy: Always` 表示常驻 Sidecar，可配置探针、端口和挂载 |
| `spec.volumes[]` | 首期支持 `emptyDir`。每个卷名唯一，挂载必须引用已声明卷，成员可指定 `readOnly`。同一运行代次内成员重启保留内容，整组销毁后清理。容器根文件系统和 PID 默认独立 |
| `containers[].ports[]` 与 Sidecar 端口 | 共用网络命名空间、IP 和 `localhost`。具名端口汇总为 `node_ports`，名称及 `(protocol, containerPort)` 分别在组内唯一，默认协议 `TCP`。同主机不同组可复用端口。首期入口只发布 HTTP over TCP。未声明的内部监听不发布，拒绝容器级 `hostPort` |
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

创建前检查宿主节点是否主动允许所选运行时、运行时版本、CPU 架构、仓库可用性、规格、端口能力、网络和配额。云端只接受该配置可用的镜像来源，不自动跨仓库复制。不能满足时明确拒绝，禁止自动改用其他区域、宿主节点或公开入口。宿主节点禁止特权容器、宿主网络、挂载 Docker 或 Podman Socket、任意宿主目录和透传宿主节点注册凭据。

## 6. 控制面和故障恢复

1. Server 根据当前用户或 Run 票据校验工作区、目标使用权和配额。在同一事务中保存期望规格、资源版本、待处理操作和审计记录，提交后才执行外部操作。创建响应携带 `Pending`，前端可以按需查询状态。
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

## 7. 数据模型和接口

| 已建表 | 职责和约束 |
| --- | --- |
| [`nodes`](../../../server/internal/database/models/nodes.go) | Server 内唯一 UID、类型、提供商、管理方式、实际父节点、创建来源、管理工作区、期望状态和版本 |
| [`node_closure`](../../../server/internal/database/models/nodes.go) | 祖先、后代及相对深度，支持整棵子树和反向路径查询 |
| [`node_workspaces`](../../../server/internal/database/models/nodes.go) | 节点在工作区内的名称、角色与授权引用。工作区内名称唯一，`(workspace_id, node_id)` 唯一 |
| [`node_providers`](../../../server/internal/database/models/nodes.go)、[`node_identities`](../../../server/internal/database/models/nodes.go) | 云配置和凭据引用与已核验资源身份分离。外部身份唯一绑定一个节点，发现来源可有多个 |
| [`node_runtimes`](../../../server/internal/database/models/node_runtimes.go) | 节点 UID、运行代次、Pod 或基础容器等外部 ID、实际映射、最近观测和释放时间 |
| [`node_containers`](../../../server/internal/database/models/node_runtimes.go) | 按节点 UID、运行代次、成员名和尝试号唯一。记录角色、初始化顺序、镜像摘要、运行时 ID、状态、退出结果和日志引用 |
| [`node_components`](../../../server/internal/database/models/node_connections.go) | 节点 UID、可选成员名、组件安装标识、类型、版本、安装和运行状态、来源、观测时间 |
| [`node_connections`](../../../server/internal/database/models/node_connections.go) | 以设备 ID 为主键关联 Client 安装。登记、公钥、证书及执行器分别复用 [`devices`](../../../server/internal/database/models/devices.go)、[`device_certificates`](../../../server/internal/database/models/device_certificates.go) 和 [`device_harnesses`](../../../server/internal/database/models/device_harnesses.go) |
| [`node_ports`](../../../server/internal/database/models/node_runtimes.go) | 不可变端口 ID、节点 UID、声明成员名、名称、传输协议和应用端口。监听器、外部地址、访问控制和有效期由入口服务管理 |
| [`node_operations`](../../../server/internal/database/models/node_operations.go)、[`node_events`](../../../server/internal/database/models/node_operations.go) | 持久化幂等键、执行锁和重试状态。审计用户、AI 或系统、操作节点、目标节点、Run、父子会话、动作和结果 |

元数据沿用 `resource_metadata`，以 `node_workspaces.id` 标识工作区投影。授权复用[权限服务](../permissionService/readme.md)，区分查看、执行器使用、创建子节点、生命周期管理和对外发布。共享控制只在管理工作区内授权，其他空间的编辑权限不能用于销毁共用节点。CPU、内存、硬盘、负载和启动耗时接入[指标服务](../metricService/readme.md)，同一个采样不按连接重复累计。归档日志走[文件服务](../fileService/readme.md)。

拟议 API 使用[云原生操作平面](../cloudNativeControlPlane/readme.md)的 `/apis/agentuse.net/v1/namespaces/{namespace}` 前缀。

| 操作 | 方法与路径 |
| --- | --- |
| 云清单同步 | `GET /nodeproviders`、`POST /nodeproviders/{name}/sync` |
| 节点管理 | `GET/POST /nodes`、`GET/PUT/PATCH/DELETE /nodes/{name}`。删除观察节点仅解除关联 |
| 直接子节点、组件与连接 | `GET /nodes?parentRef={name}`、`GET /nodes/{name}/components`、`GET/POST /nodes/{name}/connections` |
| 全部后代、指定层、深度上限 | `GET /nodes?ancestorRef={name}`，可选 `depth=2` 或 `maxDepth=3`（互斥，正整数）。不包含起点 |
| 祖先路径 | `GET /nodes/{name}/ancestors`，从根到直接宿主，过滤不可见节点 |
| 重置指定连接 | `POST /nodes/{name}/connections/{connection}/reset` |
| 状态、事件、日志、执行器和端口 | `GET /nodes/{name}/{status,events,logs,harnesses,ports}`，每次选择一个子资源 |
| 容器与分容器日志 | `GET /nodes/{name}/containers`、`GET /nodes/{name}/logs?container=web&previous=true`。多成员须指定名称，`previous` 读取该成员上一次执行 |
| 受管生命周期 | `POST /nodes/{name}/{start,stop,restart,renew}`。异步操作返回 `202` 与操作 ID，按 `Idempotency-Key` 去重 |
| 共享与入口 | `GET/PUT /nodes/{name}/access`、`GET /ingresses?nodeRef={name}` |

## 8. 迁移和验收

后续接入时先核验已有登记对应的节点身份，再绑定设备，原有执行器记录继续使用，保留历史设备 ID、凭据代次、会话、Run 和智能体版本的可追溯关系。经核验后合并重复节点。历史执行记录保留当时的身份，界面通过映射定位节点。已存在的设备不会自动获得 Docker、Podman 或云资源控制权。旧端口按[入口迁移方案](../ingressService/readme.md)重新授权。

验收覆盖云清单与 Client 先后及并发接入、相同 SN 的不同虚拟机、跨空间权限隔离、同机多连接单独重置、Server 和 Client 同时运行、多层嵌套与防环、父节点离线、云资源清理失败和同名节点重建后旧入口失效。

Docker 与 Podman 均需验证初始化失败阻断应用、Sidecar 启动门槛及逆序停止、共享卷与回环通信、同组端口冲突、跨组复用、单成员重启、重连去重、分容器日志、整组到期清理和不支持字段的拒绝行为。

拓扑验收覆盖自身行、跨层读写、子树移动与回滚、闭包重建、跨空间过滤、默认阻止销毁和显式级联。
