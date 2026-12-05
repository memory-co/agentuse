# Workspace 与多工作区 Client

> v3 设计记录。下文的旧数据回填计划适用于 v3。v4 从空数据库初始化，见[数据库配置与升级](../../docs/server/database.md)。

> 当前成员角色、数据归属和接口见 [workspaceService · 工作空间服务](../../docs/platform/workspaceService/readme.md)。

## 范围

Workspace 是 Server 上业务数据的顶层归属。首次启动自动创建 `workspace_id=default` 的工作区，已有实例升级时也使用这个 ID。只使用一个 Workspace 的安装可以继续直接进入 `default`。

每条业务记录都有唯一的 Workspace 归属。一个登录账号可以加入多个 Workspace。一台物理机器上的 AgentUse Client 可以同时连接多个 Workspace，包括同一台 Server 上的多个 Workspace。Server 在每个 Workspace 内独立登记 device。

Workspace ID 稳定，显示名可修改。普通 Workspace 使用 Server 生成的 ID。`default` 是首次进入和旧数据迁移时的固定锚点。显式选择的 Workspace 无效或已失去访问权时，页面回到有权限的 Workspace 列表，由用户选择。

```mermaid
flowchart LR
    Account["同一个登录账号"]
    Client["同一台机器上的 Client"]
    subgraph Server["同一台 AgentUse Server"]
        subgraph Default["Workspace · default"]
            MemberA["成员资格"]
            DeviceA["Device A"]
            AgentA["Agent A"]
            IssueA["Issue ↔ 协作会话"]
            MemberA --- IssueA
            AgentA --- DeviceA
            IssueA --> AgentA
        end
        subgraph Team["Workspace · Team"]
            MemberB["成员资格"]
            DeviceB["Device B"]
            AgentB["Agent B"]
            IssueB["Issue ↔ 协作会话"]
            MemberB --- IssueB
            AgentB --- DeviceB
            IssueB --> AgentB
        end
    end
    Account --> MemberA
    Account --> MemberB
    Client <-->|"Endpoint A · 私钥 A · WS A"| DeviceA
    Client <-->|"Endpoint B · 私钥 B · WS B"| DeviceB
```

## 归属和数据模型

新增 `workspaceService`，负责初始化 `default`、创建和读取 Workspace、成员与角色管理，以及从认证身份解析可用的 Workspace。Issue、Conversation、Device、Agent、Skill、Run 和文件继续由各自的 service 管理。controller 先解析 Workspace 和调用者身份，再把两者交给业务 service。跨 service 写入继续共用同一个事务。

| 对象 | Workspace 归属与约束 |
| --- | --- |
| `workspaces` | 顶层记录。保存 `id`、`name`、`created_by` 和创建时间。 |
| `users`、`workspace_members` | 每个账号记录一个所属 `workspace_id`，旧账号归 `default`，新账号归创建它的 Workspace。使用 `(workspace_id, user_id)` 保存成员关系和本地角色；账号所属 Workspace 与每次请求的活动 Workspace 可不同。 |
| `devices`、harness、能力、设备证书记录 | 与登记 Workspace 一致。每条登记独立保存凭据代次、可用 harness 和启用状态。 |
| Agents、Agent 版本及版本引用、Skills、Skill 版本 | 各自拥有 `workspace_id`，版本和引用只能指向同一 Workspace。发布 Agent 版本时，所选 device、harness 和 Skill 版本都按该 Workspace 校验。 |
| Issues、占用编号、正文版本、Updates 与来源消息引用 | Issue 可独立存在，绑定的 Conversation 必须同属一个 Workspace。父子 Issue 在同一 Workspace，分别管理各自的关联。 |
| Conversations、消息、轮次、附件 | 子会话继承父会话的 Workspace。消息接收人、附件与跨会话引用的原有权限规则在该 Workspace 内执行。 |
| Runs、已受理输入、事件、问题、控制与待投递快照 | 从来源 Conversation 取得 Workspace，再校验 device、Agent 版本、run 及关联消息同属该范围。事件去重和控制回执采用相同的范围。 |
| Server 升级历史 | 记录在 `default` 内，查询和触发仍要求实例管理员权限。升级作用于整个 Server 进程。 |

账号登录名和令牌继续在实例内唯一，登录后按 `workspace_members` 决定可访问的工作区。`users.workspace_id` 表达账号记录归属，不能替代成员资格。Workspace 页面只展示本工作区成员，账号参与其他 Workspace 的信息留在各自的成员记录里。CA、签名根密钥、迁移锁和迁移版本是实例启动基础设施。

所有 Workspace 内的业务表最终都有 `NOT NULL workspace_id`，由可信父记录或请求作用域填入。原本全局唯一的对象 ID 保持稳定，Issue 的 8 位数字编号继续保持 Server 内唯一。列表、订阅、游标、业务唯一性和更新/删除条件按 Workspace 过滤，必要索引以 `workspace_id` 开头，例如 `(workspace_id, parent_conversation_id, created_at, id)`。查到一个 UUID 或 Issue 编号也必须校验 Workspace。延续 v3 的事务与显式关联校验方式，保持 SQLite、MySQL、PostgreSQL 行为一致。

### 用户与权限

- 实例管理员负责创建 Workspace、指定首位 Workspace 管理员和管理实例级运维。业务访问仍依据目标 Workspace 的成员身份。迁移后的现有管理员同时成为 `default` 的 Workspace 管理员。
- Workspace 管理员管理本工作区成员，并在本范围内沿用当前管理员的查看与代办规则。普通成员继续按资源所有者、参与者等当前规则获得访问权限。成为成员本身不扩大到其他成员所有的会话。
- 代办目标必须是同一 Workspace 成员。用户切换 Workspace 或成员资格失效后，已有标签页、浏览器订阅和后续写入重新校验成员和角色。移除成员保留业务历史中的作者标识，已经绑定设备的资源由该 Workspace 管理员按设备和资源权限处置。

## 浏览器与 API

登录后读取 `GET /api/workspaces`，只返回当前账号可进入的工作区。顶栏的 Workspace 切换器展示名称。无显式路径时先恢复上次有权访问的 Workspace，再尝试 `default`，其余情况展示可用列表。深链接携带明确的 Workspace ID，改名对链接无影响。

工作区业务 API 统一使用 `/api/workspaces/{workspace_id}/...`，沿用现有资源路径，例如 `/api/workspaces/{workspace_id}/issues/{issue_id}`。账号登录和实例运维继续走各自入口。资源 DTO 包含所属 Workspace ID，创建请求从路径取得范围，后端校验互相引用的记录。Huma 定义是 OpenAPI、Go SDK 和前端生成类型的共同来源。旧的用户业务路径在兼容期固定作用于 `default`，且同样校验成员身份。既有 Issue、会话和附件链接可据此继续访问迁移后的记录。

浏览器通知连接绑定一个已授权的 Workspace。事件合并和分发的范围包含 Workspace、资源与资源 ID；通知后的详情请求再次校验访问权。切换工作区时建立新连接，丢弃旧连接的迟到消息。TanStack Query 按 `workspace_id` 和实际访问身份创建独立缓存，页面草稿、上传和请求回调留在发起它们的范围。发送给用户的深链接也携带所属 Workspace。

## 一台 Client 接入多个 Workspace

Workspace 管理页继续生成一条可复制的安装注册命令。用户分别从 `default` 和 Team 的设备页复制执行两次。安装脚本复用已有 Client，CLI 各保存一条注册。每次注册的 `workspace_id` 由 Server 根据设备记录确定，并通过已验证的注册应答回传。安装命令可以携带预期 ID 来校对应答。同一设备登记的 Workspace 归属在证书续签和凭据轮换时保持稳定。

```yaml
endpoints:
  - name: Default
    server_url: https://agent.example.com
    workspace_id: default
    device_id: dev_a
    credentials_file: /home/user/.agentuse/credentials/https---agent.example.com/device.json
    enabled: true
  - name: Team
    server_url: https://agent.example.com
    workspace_id: ws_team
    device_id: dev_b
    credentials_file: /home/user/.agentuse/credentials/ws-<endpoint-hash>/device.json
    enabled: true
```

- Client 保存的远端注册以 `(normalized_server_url, workspace_id)` 唯一。重复注册更新该组凭据。现有默认注册继续使用 URL 推导的 `endpoint_id` 和原目录。其他 Workspace 使用由规范化 URL 与稳定 Workspace ID 得出的确定性 ID，例如对用零字节分隔的两个值取完整 SHA-256，再加 `ws-` 前缀。
- 一个 endpoint 创建一条独立设备 WS，沿用 Client 启动快照与断线重连机制。运行中新增或停用 endpoint 在重启后生效。两条连接各有独立的收据、凭据、重连与流游标。Server 从连接认证得到的设备记录取 Workspace，Client 在建立工作连接时也核对经认证的应答。重置或停用一个 device 只作用于对应的登记。
- 派发、事件和控制的路由同时校验 Workspace 与 device。Server 签发的执行期授权绑定到 Workspace、设备代次、会话和已固定的 Agent 版本。Client 上下文依旧以 `endpoint_id + conversation_id` 定位，Workspace 由 endpoint 固定。新 Client 的业务 HTTP 请求使用带 Workspace 的路径，Server 校验路径与执行期授权一致。`/api/client/ws` 继续用于设备连接，已有公共执行事件和 run_id 分配规则保持有效。
- 本机执行容量由一个 Client 进程共享。各 endpoint 的心跳可以报告共享槽位的快照，领取时仍由本地槽位做原子准入。多个 Workspace 同时派发时总并发受同一上限约束，沿用现有容量冲突的受理回报。
- Client 二进制、适配器安装目录和本机升级属于进程维度。同一 Client 升级会重启该进程的全部 endpoint；升级前继续检查全局活动 run 和容量。Server 上各 Workspace 设备的可用性分别随其连接更新。

`Workspace` 指 Server 的业务数据边界。Client 的执行工作目录仍按 `endpoint_id/conversation_id` 前缀隔离，本机调试继续归内置 `local` 空间。首版隔离应用数据、凭据和工作目录。共用物理机运行脚本时，操作系统账号、文件权限与执行器沙箱仍决定进程级隔离。

## 文件与版本资源

新文件键使用 `workspaces/{workspace_id}/conversations/{conversation_id}/...` 或 `workspaces/{workspace_id}/skills/...`。授权源自数据库中的 Workspace 与业务引用，路径仅用于存储定位。服务先校验资源归属，再查询文件键或打开流。旧附件记录在迁移时标识为旧存储布局，由已授权记录的 `conversation_id` 和相对路径解析已有对象键。Skill 版本保留已保存的包键。这样无需搬运现有本地文件或 S3 对象即可完成数据归属迁移。

消息附件快照、正文版本、Skill 版本和 Agent 版本的稳定标识保持有效。跨对话读取依旧按现有关系授权，并额外要求同一 Workspace。独立 Workspace 如须复用内容，可以通过其各自的正常发布流程生成自己的记录。

## 初始化、迁移与兼容

1. 在版本化数据库迁移中创建 Workspace、成员表和 `default`。把已有账号和业务记录回填到 `default`，建立成员关系，保留 ID、链接、正文版本、内容和所有者。迁移对原数据重复执行时使用固定 ID 和唯一键。
2. 先回填并检查关联范围，再添加非空约束和必要索引。SQLite 和 PostgreSQL 按既有迁移事务处理。MySQL 的 DDL 分步可重入。迁移验证通过后再开始 HTTP/WS 监听。
3. 旧 Client endpoint 配置缺少 Workspace 字段时按 `default` 处理，沿用已有目录、凭据和会话快照。旧 Client 只允许使用 `default`。安全握手和注册新增 Workspace endpoint 能力标识，额外 Workspace 在登记、连接时校验该能力。安装命令先确保本机版本支持该能力，再执行注册，避免旧 Client 按 URL 覆盖默认注册。
4. 迁移保留默认 Workspace 的现有 device 证书和活动 run。兼容期内，已有的无 Workspace 票据继续做原签名、已保存投递快照、运行及失效时间校验，只有涉及的记录都归 `default` 时才使用。迁移后新签发票据包含可信的 `workspace_id`。
5. 验证无缺失归属的业务行，也无跨 Workspace 的关联。支持新工作区后，回退需使用能理解 Workspace 归属的 Server 版本，或恢复至升级前的数据备份。

## 首版验收

- 新实例进入 `default`，旧实例升级后能访问原会话、Issue、附件、设备和历史 run。
- 同一账号分别进入两个 Workspace，列表、深链接、通知、缓存和代办各自使用对应权限。
- 同一 Client 用同一个 Server URL 注册两个 Workspace。两条连接并行，收到各自的任务，目录和证书分开，执行总并发仍受共享槽位限制。
- 同一 Workspace 的 Issue、Conversation、Update 和子会话关系照常工作。跨 Workspace 的链接、版本、文件、回报、控制和通知都被隔离。
- 切换、撤销成员资格、重置单个设备、断线重连与重试时，历史保留在原 Workspace，新操作继续通过当前权限校验。

相关设计见 [Server 总览](server-main.md)、[用户](server-user.md)、[Issue](server-issue.md)、[设备](server-device.md)、[Client endpoint](client-endpoint.md)、[浏览器通知](server-browser.md) 和 [执行期授权](client-server-security.md)。
