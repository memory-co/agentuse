## routerService · 路由与分类

空间管理员可在 **设置 → 路由与分类** 中编辑模块名称、ID 和图标。模块 ID 直接用于网页链接。列表只显示 ID，省略空间前缀。改过 ID 后，当前 ID 下方会以灰色列出曾用 ID。

默认 ID 为 `explorer`、`issue`、`agent`、`node`、`model`、`asset` 和 `page`。旧链接仍可打开。例如，访问 `/default/agents` 会自动进入 `/default/agent`。这类内置兼容地址不计入曾用 ID。

### 注册分类

条目、智能体、节点、资产和页面支持二级分类。点击模块旁的「添加分类」，填写名称和 ID。分类 ID 保存后固定，图标默认沿用模块图标。

- 新分类可以在模块列表中筛选。点击分类行的图钉即可将分类添加到导航栏，入口自动使用分类 ID。再次点击会移除入口并保留分类和数据。

`node` 模块下的分类适用于所有节点，包括未安装 Client 的节点。独立分类路径和 `/{namespace}/node?category=qa` 打开同一节点列表。新建时可传 `spec.category`，也可用 `PUT /nodes/{name}/category` 提交 `{"category":"qa"}`，传空字符串即可移出分类。

接口用 `path` 保存模块 ID，分类用 `category` 保存 ID。将分类加入导航栏时，`path` 取分类 ID。移除入口时留空。

例如，将「问题」改成「工单」并添加两个分类，可以向 `PUT /api/v1/namespaces/default/routers` 提交以下内容。

```json
{
  "routes": [
    {"module":"item","name":"工单","path":"ticket","icon":"inbox"},
    {"module":"item","category":"bug","name":"缺陷","path":"bug","icon":"bug"},
    {"module":"item","category":"request","name":"需求"}
  ]
}
```

| 打开地址 | 列表范围 | 新建条目的分类 |
| --- | --- | --- |
| `/default/ticket` | 当前用户可读的全部条目 | 未分类 |
| `/default/bug` | 缺陷 | `bug` |
| `/default/ticket?category=request` | 需求 | `request` |

「缺陷」在导航栏有独立入口。「需求」可以从工单列表的分类选择器访问。资源所有者或空间管理员可在详情中更改分类，选择「未分类」可移出。更改分类不会创建内容版本。

### 地址与数据

- [`v2_routers`](../../../server/internal/database/models/routers.go) 以 `(namespace, module, category)` 为主键。模块行的 `category` 为空字符串。未配置的模块使用内置默认值。分类记录的 `path` 允许为 NULL，同一空间的非空路径唯一。
- 分类标识保存后固定。同一标识可以在不同模块或空间复用。标识和路径最长 32 个字符，以小写字母开头，可用小写字母、数字和分隔用的连字符。显示名称最多 40 个字符。
- 默认路径和已有别名会保留。访问 `/default/item/12345678` 或之前的路径时，网页会改用当前路径，保留后续路径、查询参数和锚点。清空分类路径后，历史链接落到带分类筛选的主模块。系统路径和其他路由占用的路径不可分配。
- `v2_items`、`v2_agents`、`v2_nodes`、`v2_asset`、`v2_pages` 存储分类标识。创建或移动时在事务中校验注册记录。列表在原有权限条件上按分类等值筛选，再应用视图和分页。分类不授予任何访问权限。
- [保存视图](../viewService/readme.md)也按分类区分。在分类内清空筛选或选择多个「或」条件时，列表仍限定在当前分类。网页改名不改变资源 ID、视图或 SDK 使用的资源名。

### 接口

| 操作 | 请求 |
| --- | --- |
| 读取空间路由 | `GET /api/v1/namespaces/{namespace}/routers`，空间列表的 `status.routes` 也提供完整配置 |
| 保存模块或注册分类 | `PUT /api/v1/namespaces/{namespace}/routers`，仅替换提交的记录，批量提交失败时整体回滚 |
| 删除空分类 | `DELETE /api/v1/namespaces/{namespace}/routers/{module}/{category}`，仍有资源或保存视图时返回 409 |
| 按分类列出资源 | `GET /apis/agentuse.net/v1/namespaces/{namespace}/items?category=bug` |
| 调整已有资源的分类 | `PUT /apis/agentuse.net/v1/namespaces/{namespace}/items/{item_id}/category`，请求体为 `{"category":"bug"}` 或 `{"category":""}` |

其他模块使用 `agents`、`nodes`、`assets` 和 `pages`。资源创建请求可直接传 `category`，上传资产时使用同名表单字段。使用普通 JSON 业务接口时发送 `Accept: application/vnd.agentuse.dto+json`。kubectl 读取资源时可从 `spec.category` 查看分类。
