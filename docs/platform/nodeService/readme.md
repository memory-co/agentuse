# nodeService · 节点服务

[English](readme.en.md)

> **设计草案。** 本文定义下一版 Node 资源。文末附录保留当前版本 Client 登记、认证、执行和设备 API 的实现说明。当前接口尚未切换。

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

### 直接所有者与回收

**只列全部直接所有者，不展开祖先。** 参照 Kubernetes 的[属主与附属](https://kubernetes.io/zh-cn/docs/concepts/overview/working-with-objects/owners-dependents/)，依赖方通过 `metadata.ownerReferences[]` 声明生命周期关系。承载关系可以形成多棵树，所有权可以是多对多的有向无环图。两者分别查询。

| 要回答的问题 | 字段 | 示例 |
| --- | --- | --- |
| 平台能否管理实际资源的启停与回收？ | `spec.management` | `observed` 只登记已有资源，`managed` 按授权管理。独立创建的受管节点可以没有所有者 |
| 实际运行在哪里？ | `spec.parentRef` | `pr-17` 运行在 `worker-01`，最多一个直接宿主，服务端解析并固定宿主 UID |
| 跟随哪些资源的生命周期？ | `metadata.ownerReferences[]` | `pr-17-preview` 随 `pr-17` 删除。宿主不会自动成为容器组的所有者 |
| 谁发起了操作？ | 创建来源和审计记录 | 发起创建的节点、Run、父子会话及操作者。记录来源不会授予控制权或触发级联删除 |

例如，用户明确要求临时容器组随宿主登记一起回收时，`pr-17` 可以同时引用 `worker-01` 作为宿主和所有者。下面是这时的查询结果节选，UID 来自同一工作区内 `worker-01` 的 `metadata.uid`。

```yaml
metadata:
  namespace: default
  name: pr-17
  ownerReferences:
    - apiVersion: agentuse.net/v1
      kind: Node
      name: worker-01
      uid: 12dd7136-d211-4cb5-8147-c7bdf4ed3c97
      controller: false
      blockOwnerDeletion: true
spec:
  parentRef: worker-01
  management: managed
```

此时 `worker-01 → pr-17 → pr-17-preview` 是两条直接所有权关系。入口只引用 `pr-17`。查看完整上游时按 UID 递归读取、去重并过滤权限。若一个对象确有两个直接所有者，则列出两条记录。Docker 和 Podman 组内成员属于 Node 规格，不单独写入所有者列表。

- **写入。** 首期允许同一工作区内的 Node 拥有受管 Node 或 Ingress。引用固定工作区资源的 UID，不能用名称、运行代次或跨空间共享的底层身份替代。重建同名对象生成新 UID。写入时在事务内核验类型、名称、UID 和双方权限，拒绝重复、跨空间、自引用、环和指向删除中对象的新增引用。一个对象最多一个 `controller: true`，仅由实际负责协调该对象的控制器设置。设置 `blockOwnerDeletion: true` 还要求有权删除所有者。
- **回收。** 从未设置所有者的节点独立存在。一个所有者消失时，只要仍有有效所有者就保留依赖方。最后一个所有者被删除才触发依赖回收。显式解除最后一条引用可使受管节点独立存在。停止、失联、成员重启和入口到期都不等于所有者被删除。手动删除及节点自身 TTL 仍按各自规则生效。
- **删除保护。** 前台级联删除时，标记 `Deleting` 并等待 `blockOwnerDeletion: true` 且需要回收的依赖清理完成。仍有其他所有者的依赖只解除本条关联。存在未纳入回收的实际子节点或其他空间依赖时拒绝销毁宿主。回收不得越过云资源销毁授权。移除观察节点登记不会删除真实云主机。仅在明确收到删除事件或确认资源已删除后执行回收，权限不足或查询超时需重试。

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
    - {componentRef: client-1, name: default-client, connected: true}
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

| 拟议表 | 职责和约束 |
| --- | --- |
| `nodes` | Server 内唯一 UID、类型、提供商、管理方式、实际父节点、创建来源、管理工作区、期望状态和版本 |
| `resource_owner_references` | 拟新增通用关系表。按工作区、依赖方资源 UID、所有者资源 UID 唯一，保存类型、名称、API 版本及两个控制标志。按所有者 UID 反查直接依赖，与资源元数据和回收操作在同一事务中更新 |
| `node_workspaces` | 节点在工作区内的名称、角色与授权引用。工作区内名称唯一，`(workspace_id, node_id)` 唯一 |
| `node_providers`、`node_identities` | 云配置和凭据引用与已核验资源身份分离。外部身份唯一绑定一个节点，发现来源可有多个 |
| `node_runtimes` | 节点 UID、运行代次、Pod 或基础容器等外部 ID、实际映射、最近观测和释放时间 |
| `node_containers` | 按节点 UID、运行代次、成员名和尝试号唯一。记录角色、初始化顺序、镜像摘要、运行时 ID、状态、退出结果和日志引用 |
| `node_components` | 节点 UID、可选成员名、组件安装标识、类型、版本、安装和运行状态、来源、观测时间 |
| `node_connections` | 关联 Client 组件、工作区、目标 Server、登记人、公钥指纹、凭据代次、证书状态和最近心跳。Client 私钥仍由 Client 持有 |
| `node_harnesses` | 节点上的执行器安装、版本、可用性、模型与额度，按工作区连接控制可见性和使用权 |
| `node_ports` | 不可变端口 ID、节点 UID、声明成员名、名称、传输协议和应用端口。监听器、外部地址、访问控制和有效期由入口服务管理 |
| `node_operations`、`node_events` | 持久化幂等键、执行锁和重试状态。审计用户、AI 或系统、操作节点、目标节点、Run、父子会话、动作和结果 |

元数据沿用 `resource_metadata`，拟增加不可变的工作区资源 UID，节点在不同工作区的投影各有独立 UID。授权复用[权限服务](../permissionService/readme.md)，区分查看、执行器使用、创建子节点、生命周期管理和对外发布。共享控制只在管理工作区内授权，其他空间的编辑权限不能用于销毁共用节点。CPU、内存、硬盘、负载和启动耗时接入[指标服务](../metricService/readme.md)，同一个采样不按连接重复累计。归档日志走[文件服务](../fileService/readme.md)。

拟议 API 使用[云原生操作平面](../cloudNativeControlPlane/readme.md)的 `/apis/agentuse.net/v1/namespaces/{namespace}` 前缀。

| 操作 | 方法与路径 |
| --- | --- |
| 云清单同步 | `GET /nodeproviders`、`POST /nodeproviders/{name}/sync` |
| 节点管理 | `GET/POST /nodes`、`GET/PUT/PATCH/DELETE /nodes/{name}`。删除观察节点仅解除关联 |
| 直接子节点、组件与连接 | `GET /nodes?parentRef={name}`、`GET /nodes/{name}/components`、`GET/POST /nodes/{name}/connections` |
| 重置指定连接 | `POST /nodes/{name}/connections/{connection}/reset` |
| 状态、事件、日志、执行器和端口 | `GET /nodes/{name}/{status,events,logs,harnesses,ports}`，每次选择一个子资源 |
| 容器与分容器日志 | `GET /nodes/{name}/containers`、`GET /nodes/{name}/logs?container=web&previous=true`。多成员须指定名称，`previous` 读取该成员上一次执行 |
| 受管生命周期 | `POST /nodes/{name}/{start,stop,restart,renew}`。异步操作返回 `202` 与操作 ID，按 `Idempotency-Key` 去重 |
| 共享与入口 | `GET/PUT /nodes/{name}/access`、`GET /ingresses?nodeRef={name}` |

## 8. 迁移和验收

先按既有登记生成节点、连接与执行器映射，保留历史设备 ID、凭据代次、会话、Run 和智能体版本的可追溯关系。经核验后合并重复节点。历史执行记录保留当时的身份，界面通过映射定位节点。已存在的设备不会自动获得 Docker、Podman 或云资源控制权。旧端口按[入口迁移方案](../ingressService/readme.md)重新授权。

验收覆盖云清单与 Client 先后及并发接入、相同 SN 的不同虚拟机、跨空间权限隔离、同机多连接单独重置、Server 和 Client 同时运行、多层嵌套与防环、父节点离线、云资源清理失败和同名节点重建后旧入口失效。

Docker 与 Podman 均需验证初始化失败阻断应用、Sidecar 启动门槛及逆序停止、共享卷与回环通信、同组端口冲突、跨组复用、单成员重启、重连去重、分容器日志、整组到期清理和不支持字段的拒绝行为。

所有权测试覆盖三层依赖仅保存直接引用、多个所有者逐一删除、显式解除引用、前台删除等待、同名重建、跨工作区及环路拒绝。

## 附录 · 当前版本的 Client 登记与执行

以下为现行实现，供迁移核对。这里的 Device 对应登记身份，现有表名、接口、协议和证书约束继续按当前实现解释。

**设备（Device）是 Client 在一个工作区里的执行身份。** 一台电脑可以只运行一个 Client，同时接入多个工作区。每个工作区有独立的设备 ID、凭据和 WebSocket，执行容量由本机 Client 统一分配。

### 1. 从登记到执行

[![同一个 Client 以两个设备身份接入同一 Server 的两个工作区。注册凭据和连接各自独立，本机 Harness 和执行容量由 Client 管理。](./connections.svg)](./connections.svg)

1. **登记。** 用户在目标工作区创建设备。Server 保存工作区、所有者和公钥指纹，在创建或重置时返回含 Ed25519 私钥的注册命令。设备列表不返回私钥。
2. **连接。** Client 导入私钥，主动连接 `/api/client/ws`，证明持有私钥并取得设备证书。Server 从设备身份确定工作区。认证后，Client 上报版本、能力和本机检测到的 Harness，并用心跳报告执行容量。
3. **执行。** 会话消息固定目标 Agent 的版本、设备和 Harness。Server 通过对应设备的连接投递，Client 调用本机 Harness 并上报事件和结果。设备证书用于连接身份，读取执行上下文、附件等业务数据使用限于本次输入或 Run 的短期票据。[消息如何派发与记录 Run](../runService/readme.md)

### 2. 设备信息与执行器使用范围

**设备信息权限**控制谁能看到设备详情、网络地址和监控数据。编辑者还可修改设备名称。设备登记人和空间管理员可以管理设备信息权限、重置凭据、升级和删除设备。

**账号剩余额度**随设备信息权限展示。Client 在连接成功、安装、升级或重新启用执行器时查询，之后每 30 分钟与模型发现一起刷新。仅对声明了 [`usage`](../../../harnessctl/README.md#23-usage--查询账号剩余额度) 的适配器执行查询。模型与额度的结果独立处理，随同一轮心跳上报。额度不变也会刷新成功时间，查询失败保留旧值，明确的空列表清空旧值。每次 Run 的 Token 统计仍由执行结果提供。

设备详情按执行器展示各项剩余百分比、分组、名称和可选重置时间。设备离线、执行器不可用、超过 35 分钟没有成功刷新，或某项已到重置时间时，对应数据标为过期。仅有执行器使用权限的成员无法通过 `GET /devices/runtimes` 读取账号额度。

**执行器使用范围**由设备登记人逐项设置。Client 首次上报的执行器默认「仅自己可用」。选择「空间内公开」后，当前空间的所有成员都能用该执行器在这台机器上运行自己的智能体。设备信息权限、其他执行器和端口的授权保持不变。

例如，在一台设备上单独公开 Codex，保留 Claude 为私有。

```yaml
spec:
  harnesses:
    codex: namespace
    claude: private
```

[权限服务](../permissionService/readme.md)以 `device_harnesses.id` 为授权键。`private` 对应空授权，`namespace` 对应一条 `NamespaceMembers` 的 `user` 授权。重连、升级适配器和暂时未检测到执行器都保留设置。重置登记或删除设备会清除对应授权。新登记的执行器默认为私有。

发布智能体、提交消息和派发排队任务时会检查智能体所有者的执行器权限。改回私有后，其他成员的智能体不能再提交新任务，尚未派发的任务等待重新公开。已派发的任务继续执行。登记人仍可通过[共享智能体](../agentService/readme.md)提供服务。

`pending` 表示待注册，`online` 表示 Client 已连接，`offline` 表示已断开。设备离线时，已记录的 Run 保留真实状态。

**设备序列号（SN）** 由 Client 启动时在后台尝试读取一次。Linux 优先读取 DMI 的 `product_serial`，不可用时尝试设备树的 `serial-number`。macOS 读取 `IOPlatformSerialNumber`，Windows 查询 `Win32_BIOS.SerialNumber`。采集使用 Client 当前权限，读取失败、权限不足、厂商占位值或无效值均留空。首次心跳时尚未完成的结果随后续心跳上报，不阻塞连接。

Server 保存最近一次上报的 `devices.sn`，设备详情和[云原生操作平面](../cloudNativeControlPlane/readme.md)的 `status.sn` 沿用设备可见范围。一个 Client 的各登记会收到相同的本机 SN。序列号可能重复或缺失，仅用于资产核对，认证仍依赖设备凭据。

**主机名和 IP** 在设备列表和详情中显示，跟随设备的可见范围。主机名与设备名称分别保存。本地 IP 包含启用网卡上的 IPv4 和 IPv6 地址，列表只显示第一个地址和其余地址数量，详情列出所有地址。

启用远程连接的 Client 在启动时读取一次主机名和本地 IP，同时在后台分别查询公网 IPv4 和 IPv6。两项查询并行执行，每项按顺序尝试 ipify、icanhazip 和 ident.me 的对应地址，每次 HTTPS 请求最多等待 2 秒。每项查到首个有效地址即停止，失败的字段留空。使用 NAT 或代理时，显示的是外部服务看到的出口地址。

所有连接和重连共用进程内存中的结果。切换网络后，重启 Client 可重新采集。设备离线时保留最近上报的信息，重置设备会清空这些字段。

**资源使用情况**沿用设备的可见范围。启用远程连接时，Client 的[后台采样任务](../../../client/internal/service/run/device_metrics.go)每 10 秒更新一次，所有工作区连接共用同一份快照。心跳携带最近一次完成的采样，首份心跳可能尚无数据。采样不阻塞心跳，也不影响派发容量。

| 指标 | 计算方式 |
| --- | --- |
| 平均负载 | 操作系统报告的 1、5、15 分钟平均负载 |
| CPU | 采样窗口为 1 秒。整机忙碌比例乘以逻辑核数得到已用核数。例如 8 核设备忙碌 25% 时显示 2 / 8 核 |
| 内存 | 物理内存总量减去可用量，包含其他进程的用量 |
| 磁盘 | Client 会话工作目录所在文件系统的已用空间和总容量 |

Server 在更新 `last_seen_at` 时一并覆盖 `devices.metrics`，该字段只保留最新快照。历史采样由[指标服务](../metricService/readme.md)异步保存，设备详情可查看趋势。设备离线后可查看最后采样时间和用量，重置时清空。未上报的指标显示为「—」。

**Harness 是设备本机的执行接入**，例如 Codex、Claude 或 Pi。Client 检测并上报 `available`。内置框架随 Client 发版，设备只上报名称与可用性。自定义框架还会上报实际版本和 revision。派发需要连接在线、目标 Harness 已检测到且有权使用，能否接新任务还取决于 Client 上报的容量。设备详情显示检测结果。Server 设置展示工作区自定义框架目录和设备实际版本。管理员选用版本后，设备通过下次心跳响应接收选择，离线设备重连时同步。缺包时才建立下载连接。 [执行框架服务](../harnessService/readme.md)

**重置和删除**都会撤销旧证书并断开连接。重置保留设备 ID，替换公钥指纹并增加凭据代次，需要 Client 重新登记。删除移除设备及其 Harness 和能力记录，历史 Agent 版本仍指向旧设备。更换执行设备时需发布新的 Agent 版本。[智能体服务](../agentService/readme.md)

**端口。** 设备登记人可以在设备页配置[设备端口](../agentuse-proxy/readme.md)。Client 负责管理独立的 Proxy 进程，端口访问范围与设备使用范围相互独立。重置设备密钥会移除全部托管端口。

已受理的活动 Run 可在当前执行设备上开启私有临时端口，要求会话所有者与设备登记人一致。父会话协调者能查看、关闭自己创建的直接子会话所开的端口。Server 同时记录实际操作的 Run 和端口所属的父子会话。详见[端口生命周期](../agentuse-proxy/readme.md)。

### 3. 服务端身份与设备凭据

**设备信任的是 Server 的 CA。** 首次登记时，Client 校验注册命令中的 CA 指纹并保存这份信任。之后重连时，Client 核对 `ServerID` 并验证由该 CA 签发的通道证书。Server 校验设备提交的证书，并按数据库中的设备 ID、公钥指纹、凭据代次、有效期和吊销状态决定是否接受连接。设备自己的私钥在登记后由 Client 保管。 [首次接入与认证](../../../designs/v3/client-server-security.md)

配置服务在 `settings` 的 `server.security` 中保存实例共用的设备 CA、通道身份和签名密钥。设备服务在 `device_certificates` 中按设备所在工作区管理证书登记和吊销。 [配置服务](../settingService/readme.md)

Server 重启、升级或重建 Pod 时，从同一个数据库加载安全材料。通道证书到期前会用原 CA 续签，`ServerID` 取自原 CA 的指纹。WebSocket 中断后，证书仍有效且未被吊销的设备能自动重连。重连会重新上报在线状态和执行容量。

本次大版本升级需要空库。新库中的设备需要重新登记。首次启动可导入原有 CA 和签名密钥，并核对启动日志的 `ServerID`。导入密钥不会恢复设备登记、授权或账号。 [初始化与恢复步骤](../../server/database.md#服务端安全身份)

### 4. 数据库表

以下是 v4 中的核心表。点击表名可查看 Go 定义。

| 表 | 主键与关联 | 职责 |
| --- | --- | --- |
| [`devices`](../../../server/internal/database/models/devices.go) | `id`，关联 `workspace_id`、`user_id` | 登记身份、`public_key_hash`、`credential_generation`、连接状态、主机名、IP 和 Client 版本 |
| [`device_certificates`](../../../server/internal/database/models/device_certificates.go) | `serial`，关联 `device_id` | 证书代次、有效期与撤销记录 |
| [`device_harnesses`](../../../server/internal/database/models/device_harnesses.go) | `(device_id, harness)` | 授权键 `id`、检测状态 `available`、自定义框架的发布版本和 `harness_revision`、模型目录 `models`、`default_model` 及额度快照 `usage` 和最后成功上报的 Unix 时间（秒）`usage_updated_at` |
| [`device_ports`](../../../server/internal/database/models/device_ports.go) | `id`，`(device_id, port)` 唯一 | 工作区、HTTP 端口号、名称、启用状态、时间戳、有效期、到期时间、所属会话与父会话 |
| [`device_port_events`](../../../server/internal/database/models/device_ports.go) | `id` | 动作、操作身份、Run、执行设备、目标设备、父子会话和端口快照 |
| [`device_capabilities`](../../../server/internal/database/models/device_capabilities.go) | `(device_id, capability)` | Client 声明的设备级能力，例如远程升级 |

### 5. 接口

列表支持通过 `filters` 按状态、登记人和使用范围组合筛选。设备详情沿用列表的读取权限。成员可以查看获授权的设备。[保存视图](../viewService/readme.md)

管理接口加前缀 `/apis/agentuse.net/v1/namespaces/{namespace}`。普通用户管理自己的设备，工作区管理员可管理该工作区内的设备。请求、响应和权限见 [Server API](../../server/api.md)。

下表使用业务格式，请在请求中加入 `Accept: application/vnd.agentuse.dto+json`。使用 kubectl 时，资源名称和字段见[云原生操作平面](../cloudNativeControlPlane/readme.md)。 使用业务格式创建时会返回一次性注册凭据。用 YAML 创建设备后，调用 `POST /devices/{name}/reset` 获取注册命令。

| 场景 | 方法与路径 |
| --- | --- |
| 读取设备详情 | `GET /devices/{id}` |
| 管理设备端口 | `GET /devices/{id}/ports`, `POST /devices/{id}/ports`, `PUT /devices/{id}/ports/{port_id}`, `DELETE /devices/{id}/ports/{port_id}` |
| 登记人查看记录 | `GET /devices/{id}/ports/history` |
| 活动 Run 管理预览 | `GET /conversations/{id}/ports`, `POST /conversations/{id}/ports`, `POST /conversations/{id}/ports/{port_id}/close` |
| 列出或登记设备 | `GET /devices`、`POST /devices` |
| 端口共享 | `GET /deviceports` 列出有权访问的端口。登记人用 `GET /deviceports/{id}/access` 和 `PUT /deviceports/{id}/access` 管理授权 |
| 管理共享 | `GET /devices/{id}/access`、`PUT /devices/{id}/access` |
| 重置凭据或删除设备 | `POST /devices/{id}/reset`、`DELETE /devices/{id}` |
| 读取执行器名称及可用设备 | `GET /harnesses`、`GET /devices/runtimes`。运行时列表随有使用权限的执行器返回已存储的模型列表和可为空的默认模型，设备离线也可读取。 |
| 设置执行器使用范围 | `PUT /devices/{id}/harnesses/{harness}`，请求体为 `{"scope":"private"}` 或 `{"scope":"namespace"}` |
| 查询正式版本和请求升级 | `GET /devices/latest-release`、`POST /devices/{id}/upgrade` |

使用资源名读取状态时，调用 `GET /devices/{name}/status` 或 `GET /devices/{name}/harnesses`。`{name}` 取自 `metadata.name`，默认把 `dev_` 前缀映射为 `dev-`。Client 能读取机器序列号时，设备资源的 `status.sn` 会包含该值。

设备通道使用 `GET /api/client/ws` 升级为 WebSocket，协议为 `agentuse-client/3`。首次注册、认证连接、证书续签和执行上报均走这个通道。[安全通道与执行授权](../../../designs/v3/client-server-security.md)

### 相关文档

- [设备功能帮助](../../server/devices/schema/readme.md) · [Client 接入步骤](../../client/cli.md#接入-server)
- [工作空间服务](../workspaceService/readme.md) · [历史设计 · 设备](../../../designs/v3/server-device.md)
