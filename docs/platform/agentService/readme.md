## agentService · 智能体服务

用户在会话里可以一直用同一个 `@ID` 找到智能体，同时更新它的指令、资产或执行设备。智能体服务保存稳定的身份和每次发布的配置，让新绑定使用当前配置，也让历史执行能追溯到当时的配置。

### 1. 身份与版本

创建智能体时同时发布第 1 版。身份保存工作区、所有者、使用范围和当前版本指针。版本保存名称、说明、管理者 `manager`、执行者列表 `executors`、指令及固定的资产版本。管理者恰有一项，执行者可配置 1 至 64 项。每项由设备 ID、CLI 对应的 Harness 名称和可选模型组成。模型留空时使用该 CLI 的默认值。

所有者或工作区管理员可从「智能体」列表点开条目，在设置面板修改配置并发布新版本。也可以从「历史版本」载入旧配置，在同一面板核对后发布。

发布时提交完整配置和 `base_version_id`。基准仍是当前版本时，Server 在同一事务保存新版本并更新指针。内容相同则返回当前版本，基准已过期则返回 409。以旧配置恢复时也发布一个新版本。

使用范围默认为 `private`，只有所有者可以在自己的会话里选用。设为 `workspace` 后，同工作区成员可以选用该智能体，任务仍在它配置的设备上执行。调用者保有其会话的访问权限，执行凭据按当前会话限定范围。智能体的配置与历史版本由所有者或工作区管理员管理。切换范围独立于配置版本，改回 `private` 后停止接受其他成员的新调用，已提交的任务按固定版本继续执行。

#### 筛选与保存视图

在「智能体」页可以按创建人、使用范围和执行器筛选。组内条件同时满足，组间满足任一组即可。执行器按当前版本的管理者或任一执行者匹配，一个智能体只展示一次。普通成员只能按执行器筛选自己能查看配置的智能体。共享视图沿用查看者的权限。

修改条件后点击列表左侧的「保存视图」。首次保存可选择个人视图或工作区共享。修改自己的视图会覆盖原条件，链接保持不变。其他成员可从视图菜单复制一份。[视图服务](../viewService/readme.md)

### 2. 管理者与执行者

| 对话位置 | 选择规则 |
| --- | --- |
| 单体模式 | 首次将消息交给某个智能体时，从它有权使用且已启用的在线执行者均匀随机选一项。全部可用执行者离线时，随机选一项排队，等待设备重连。 |
| 协作模式的主对话 | 每个参与的智能体始终通过该对话绑定的管理者运行。 |
| 协作模式的子对话 | 管理者按任务选择当前智能体版本中的执行者编号，Server 校验设备权限、在线状态和 Harness。子对话以同一个智能体身份运行，使用该执行者的设备、CLI 和模型。 |

Server 按 `(conversation_id, agent_id)` 固定智能体版本和运行时。新消息、重试和父对话收到的子轮次回报都沿用绑定。发布新版本后，首次调用该智能体的对话使用新版本。子对话需要更换执行者时，管理者创建新子对话并带上任务上下文和已完成的工作。

管理者用 `context conversation executors` 查看可用执行者及当前主对话中的完成数、失败数和平均运行时长，按任务选择 `context conversation create --executor N MESSAGE`。Server 从已保存的运行记录计算这些指标，取消计入失败数。[会话服务](../conversationService/readme.md) · [执行服务](../runService/readme.md)

### 3. 与设备、资产和执行的关系

- **设备与 Harness。** 智能体可以使用其所有者的设备或同工作区共享设备。发布版本及提交新任务时，Server 校验设备使用权限和 Harness 的可用与启用状态。更换设备时发布新配置，历史版本保留原设备和 Harness。[设备服务](../deviceService/readme.md)
- **资产。** 每个智能体版本通过 `assets` 按顺序固定最多 64 组 `asset_id` 和 `asset_version`。切换文件、技能或配置版本时需要发布新的智能体版本。[资产服务](../assetService/readme.md)
- **会话与执行。** 消息保存时从绑定生成派发目标，固定 `agent_version_id`、`device_id`、`harness` 和模型。Client 从投递消息获取本次运行时，并用执行授权读取固定的指令和资产。删除智能体后，它从可选目标中移除，历史版本仍可用于追溯。[会话服务](../conversationService/readme.md) · [执行服务](../runService/readme.md)

### 4. 数据库表

| 表 | 主键与关联 | 职责 |
| --- | --- | --- |
| [`agents`](../../../server/internal/database/models/agents.go) | 主键 `id`，关联 `workspace_id`、`user_id` 和 `current_version_id` | 稳定身份、所有者、使用范围 `visibility`、当前版本和软删除状态 |
| [`agent_versions`](../../../server/internal/database/models/agent_versions.go) | 主键 `id`，`(agent_id, version)` 唯一 | 不可变的配置快照，包含 `manager`、有序 `executors` 和指令 |
| [`agent_assets`](../../../server/internal/database/models/agent_assets.go) | 主键 `(agent_version_id, asset_id)`，`(agent_version_id, position)` 唯一 | 固定资产版本号 `asset_version` 和加载顺序 |

### 5. 接口

此版需使用新数据库，现有部署可先手工迁移表结构并初始化对话运行时绑定。Server 和 Client 一起升级。

以下路径统一加前缀 `/apis/agentuse.net/v1/namespaces/{namespace}`。普通用户管理自己的智能体，工作区管理员可管理该工作区内的智能体。[Server API](../../server/api.md)

下表使用业务格式，请在请求中加入 `Accept: application/vnd.agentuse.dto+json`。使用 kubectl 时，资源名称和字段见[云原生操作平面](../cloudNativeControlPlane/readme.md)。

| 场景 | 方法与路径 |
| --- | --- |
| 列出或创建智能体 | `GET /agents`、`POST /agents` |
| 读取当前配置 | `GET /agents/{id}` |
| 查看最近运行 | `GET /agents/{id}/runs` |
| 设置使用范围 | `PATCH /agents/{id}/visibility`，请求体含 `visibility` |
| 发布配置或查看版本历史 | `POST /agents/{id}/versions`、`GET /agents/{id}/versions` |
| 读取固定版本 | `GET /agents/{id}/versions/{version_id}` |
| 删除智能体 | `DELETE /agents/{id}` |

智能体详情中的「最近运行」按创建时间倒序列出当前工作区内该智能体最近 10 次运行，包含各版本和子会话。点击记录会在新标签页打开对应会话，定位到本次运行的首条输入。列表只返回摘要，运行事件在会话中按需加载。

`GET /agents` 的可选参数 `filters` 是 JSON 数组字符串，发请求时需做 URL 编码。创建人 `user_id` 使用实际账号 ID，可从 `GET /users/filter-people` 获取。以下条件匹配工作区共享且使用 Codex 的智能体，或 Alice 拥有的智能体。

```json
[
  [{"field":"visibility","value":"workspace"},{"field":"harness","value":"codex"}],
  [{"field":"user_id","value":"alice"}]
]
```
