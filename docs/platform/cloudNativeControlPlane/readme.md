# 云原生操作平面

> [供应商服务](../providerService/readme.md) 使用命名空间资源 `providers`，支持 GET、POST、PUT、DELETE 和 `verify`、`inventory`、`discover`、`import` 四个子资源。凭据只写，禁用 apply。 使用 `kubectl get provideradapters -n default` 查询只读的[适配器目录](../infractl/readme.md)。

> [Node](../nodeService/readme.md) 已接入命名空间资源 API。使用 `kubectl get nodes.agentuse.net -n default` 与 Kubernetes 核心 Node 区分。`spec.parentRef` 表示运行宿主，允许级联删除时通过只读 `metadata.ownerReferences` 展示直接所有者及 UID。[Ingress](../ingressService/readme.md) 仍是独立设计。

AgentUse Server 可以直接作为 `kubectl` 的服务地址。管理员可以查询设备、用 YAML 管理智能体和条目，再回到网页查看同一份数据。无需安装 Kubernetes 集群、CRD、etcd 或额外的代理。

## 连接自己的 Server

准备能访问目标工作区的 AgentUse 用户 API 令牌和受信任的 HTTPS 地址。单独保存以下配置到 `~/.kube/agentuse`，替换示例地址和令牌，并限制文件权限。使用私有 CA 时在 `cluster` 中配置 `certificate-authority`，指向 HTTPS 证书的 CA 文件。设备注册私钥不能用作用户令牌。

```yaml
apiVersion: v1
kind: Config
clusters:
  - name: agentuse
    cluster:
      server: https://agentuse.example.com
users:
  - name: operator
    user:
      token: REPLACE_WITH_AGENTUSE_USER_TOKEN
contexts:
  - name: agentuse
    context:
      cluster: agentuse
      user: operator
      namespace: default
current-context: agentuse
```

```sh
chmod 600 ~/.kube/agentuse
export KUBECONFIG="$HOME/.kube/agentuse"
kubectl api-resources
kubectl get namespaces
kubectl get devices -A
kubectl get devices -o custom-columns=NAME:.metadata.name,UID:.metadata.uid,SN:.status.sn,HOST:.status.hostname
kubectl get agents,items,runs -n default
```

每个工作区对应一个 Namespace。现有工作区沿用原标识，实例管理员可以用 `kubectl create namespace blue-team` 创建新空间。用户只能列出已加入的空间，`-A` 按每个空间的成员角色分别查询。共享智能体的普通使用者看不到指令、运行配置和可能包含完整配置的 Apply 注解。标签会随资源公开，请勿写入密钥。

## 第一次 Apply

先确认设备已检测到执行器，且智能体所有者有权使用。从 `kubectl get devices` 复制设备名称，替换下面的两处示例值。保存为 `assistant.yaml`。

```yaml
apiVersion: agentuse.net/v1
kind: Agent
metadata:
  name: assistant
  namespace: default
  labels:
    team: product
spec:
  displayName: 产品助手
  access: []
  manager:
    device: dev-0123456789abcdef
    harness: claude
  executors:
    - device: dev-0123456789abcdef
      harness: claude
  instructions: 总结本次讨论并列出待确认的问题。
```

```sh
kubectl apply -f assistant.yaml
kubectl get agents -l team=product
kubectl get agent assistant -o yaml
```

再次提交相同配置会保留原智能体版本。修改指令再提交会发布新版本，已绑定的会话继续使用原版本。在 `spec.access` 中可向指定用户或空间全体成员授权，见[资源权限](../permissionService/readme.md)。管理者和执行者的选择规则见[智能体服务](../agentService/readme.md)。

## 资源与子资源

| 资源 | 支持的操作 |
| --- | --- |
| Namespace | 查询、创建、Apply、修改标签、条目定义和[菜单别名](../workspaceService/readme.md#菜单别名)。名称固定，不支持删除 |
| Agent | 查询、创建、Apply、删除。运行时引用设备名和框架，资产绑定使用 `assets: [{name, version}]` |
| Device | 查询、创建、Apply、删除。配置名称和设备信息权限。登记人可在 `spec.harnesses` 按执行器名称指定 `private` 或 `namespace`。Client 上报设备状态和机器 SN，容器 SN 由 Server 生成 |
| Item | 查询、创建、Apply、归档。配置 `title`、`body`，创建时可指定 `conversation`。已有会话的绑定由子资源管理 |
| Asset | 查询、删除、通过 `spec.access` 管理已有资产授权。文件上传和版本沿用业务接口 |
| Conversation | 查询、删除。会话消息沿用业务接口 |
| Page | 查询、创建、Apply、删除。授权放在 `spec.access`，只修改授权会保留当前草稿和发布版本 |
| DevicePort | 查询端口。设备登记人可用 `spec.access` 管理已有端口的授权 |
| Run、Harness、Model | 查询。对应运行记录、设备上报的框架和模型使用统计 |

设备的默认资源名将 `dev_…` 映射为 `dev-…`，底层 ID、凭据和历史引用保持稳定。用 YAML 创建的设备和条目用指定名称找到底层记录。按 `metadata.uid` 唯一区分登记。机器 SN 可能缺失或重复，容器 SN 为 `container:<登记 UID>`，详见[设备服务](../clientService/readme.md)。其他不符合命名规则的标识由服务端编码，以列表返回的名称为准。

资源前缀是 `/apis/agentuse.net/v1/namespaces/{namespace}`。下表中的路径都相对于此前缀。一次性动作单独调用，重复 Apply 不会重置设备或取消任务。

| 请求 | 效果 |
| --- | --- |
| `GET`、`PUT /{resource}/{name}/access` | 读取或替换智能体、设备、资产、页面或端口的整份共享名单。主体和角色见[资源权限](../permissionService/readme.md) |
| `GET /devices/{name}/status` | 查看最近一次设备状态 |
| `POST /devices/{name}/reset` | 撤销原凭据，清除端口配置，生成一次性返回的新注册命令。仅在首次为 YAML 创建设备取凭据或确需重置时调用 |
| `POST /devices/{name}/upgrade` | 请求在线设备升级 |
| `GET /devices/{name}/harnesses`、`GET /devices/{name}/ports` | 查询框架和端口 |
| `GET /agents/{name}/versions`、`GET /agents/{name}/runs` | 查看历史配置和近期运行 |
| `GET /runs/{name}/log`、`GET /runs/{name}/events` | 读取输出或事件 |
| `POST /runs/{name}/cancel`、`POST /runs/{name}/requests/{id}/reply` | 取消或回答交互请求 |

```sh
kubectl get --raw /apis/agentuse.net/v1/namespaces/default/devices/dev-0123456789abcdef/status
```

## 请求如何落库

1. [发现接口](../../../server/internal/controller/kube/discovery.go)提供 `/version`、`/api`、`/apis`、资源清单与 `/openapi/v2`。核心空间地址为 `/api/v1/namespaces`。反向代理需要完整转发这些路径和 Authorization 请求头。
2. [统一路由](../../../server/internal/controller/cloud.go)解析命名空间，复用现有用户、成员和资源授权。网页和 SDK 也使用这些地址。默认返回资源对象或 Table，分页列表、会话快照和需要返回注册命令的表单通过 `Accept: application/vnd.agentuse.dto+json` 选择业务格式。共享授权统一使用 `access`。网页条目地址仍使用各空间的 `itemCode`，发现接口固定使用 `items`。
3. [资源读取](../../../server/internal/controller/cloud_read.go)从业务表构建 `metadata`、`spec`、`status`。数据库保留现有工作区外键，命名空间不会产生另一份成员关系。读取设备不会返回注册私钥。
4. 普通 `kubectl apply` 由客户端根据上次提交的注解、当前资源和新清单计算补丁。[服务端写入](../../../server/internal/controller/cloud_write.go)校验字段、资源身份和版本，通过领域服务提交。资源名、标签、注解和并发修订标识保存在 [resource_metadata](../../../server/internal/database/models/resource_metadata.go)，与业务变更共用事务。读取旧版本后覆盖写入可能收到 409，应重新获取再合并修改。
5. 支持 JSON Merge Patch、JSON Patch 和普通客户端 Apply。未实现 Watch、Server-Side Apply、服务端 dry-run 或完整 Kubernetes 控制器语义。网页继续通过原有通知连接刷新数据。

[原生 kubectl 集成测试](../../../server/internal/controller/cloud_test.go)使用本地 HTTPS Server 和临时 kubeconfig。在已安装 kubectl 的仓库根目录运行 `go test -count=1 ./server/internal/controller -run TestKubectlControlPlane -v`。

`Page` 资源支持 get、list、create、update、patch、delete 和 apply。`/pages/render` 与 `/pages/{name}/render` 是渲染入口。详见[页面服务](../pageService/readme.md)。
