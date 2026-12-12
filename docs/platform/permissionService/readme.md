## permissionService · 资源权限

智能体、设备和直接上传的资产共用一套共享设置。所有者或空间管理员可以把资源分享给指定成员或当前空间的全部成员。网页、API 和 YAML 读写同一份授权。

### 1. 角色如何生效

| 角色 | 智能体 | 设备 | 资产 |
| --- | --- | --- | --- |
| `viewer` 仅查看 | 名称、说明和版本号 | 设备信息和执行器状态 | 基本信息 |
| `user` 可使用 | 在自己的会话中调用，查看最近执行 | 为自己的智能体选择已启用的执行器 | 读取版本、预览、下载、绑定或查询 |
| `editor` 可编辑 | 查看配置和历史，发布新版本 | 改名称、启停执行器 | 发布新版本 |

每行包含上一行的能力。成员同时匹配个人授权和空间授权时取较高角色。个人授权无法降低空间授权。要取消某个成员的全部访问，需同时检查空间授权。成员退出空间时，系统会删除给该成员的个人授权。

所有者由资源记录确定。`owner` 不能通过共享设置授予。所有者和空间管理员可管理授权和删除资源。设备重置、升级和端口沿用各自的管理规则。管理权限不会自动把其他成员的私有智能体或设备加入自己的执行选项。

### 2. 用 YAML 共享

在[云原生操作平面](../cloudNativeControlPlane/readme.md)的智能体清单中加入下列字段。`User.name` 填空间成员的用户 ID，`NamespaceMembers` 只代表资源所在空间，无需填写名称。

```yaml
spec:
  access:
    - subject:
        kind: NamespaceMembers
      role: user
    - subject:
        kind: User
        name: alice
      role: editor
```

所有成员都能调用这个智能体，Alice 还可以发布版本。要只允许 Alice 编辑，移除第一项。省略 `access` 会保留已有授权，显式写 `access: []` 会清除全部共享。只改授权不会生成智能体版本或资产版本。

已有资产的内容仍通过文件上传接口管理。对已有资源也可以直接用合并补丁修改授权。下例取消共享，请将名称替换成自己的资源名。

```sh
kubectl -n default get agent assistant -o yaml
kubectl -n default patch agent assistant --type=merge -p '{"spec":{"access":[]}}'
```

### 3. 网页和 API

打开资源的共享设置，选择空间角色或添加成员，确认后保存。新建表单中的授权会和资源一起提交。智能体和设备初始仅所有者可用，直接上传的普通文件沿用空间可用的默认值，其他上传类型默认私有。

资源前缀为 `/apis/agentuse.net/v1/namespaces/{namespace}/{resource}/{name}`。`resource` 取 `agents`、`devices` 或 `assets`。

| 接口 | 行为 |
| --- | --- |
| `GET …/access` | 返回 `{"access":[...]}`，仅所有者和空间管理员可读完整名单 |
| `PUT …/access` | 用同一结构整组替换。成功返回 204。空数组撤销，缺失字段、空值、重复主体、跨空间成员和未知角色均拒绝 |

新建智能体、设备的业务 API 接受 `access` 数组，上传资产的 multipart 表单使用同名字段传 JSON 数组字符串。列表返回的 `access_role` 是当前用户的资源角色，`shared` 表示有显式授权。视图筛选 `private` 匹配无授权，`shared` 匹配任何共享，`workspace` 匹配全空间可使用或可编辑。收录文件按 `conversation` 筛选。

### 4. 服务边界与升级

- [权限服务](../../../server/internal/service/permission/service.go)维护 [resource_permissions](../../../server/internal/database/models/resource_permissions.go)。空间、资源类型、资源 ID、主体类型和主体 ID 共同唯一。业务服务负责资源生命周期，创建、更新和删除授权与资源变更在同一事务提交。
- [Scope、Allowed、GetRole 和 Can](../../../server/internal/service/permission/scope.go)负责查询范围和操作检查。先限制空间和授权，再应用筛选和分页。读列表批量加载角色。提交后，原有和新增的授权对象收到刷新通知。
- 智能体调用权限不会单独授予对底层设备或资产的访问。派发时仍检查智能体所有者能否使用设备。编辑者新增的依赖还须本人可用。已经提交的任务及执行凭据受原有的版本和时限约束。
- 从会话收录的文件继承来源会话权限。内置 `agentuse` 数据源由系统维护。外部数据源仍须通过[资产服务](../assetService/readme.md)的连接和查询检查。页面、端口、会话和执行凭据保留自己的权限边界。
- [迁移 0029](../../../server/internal/database/migrate_permissions.go)把旧的空间可用资源转为 `NamespaceMembers` 的 `user` 授权，私有资源不生成授权。原 `visibility` 列不参与鉴权。兼容接口从授权计算使用范围，旧客户端切换使用范围只更新空间授权，保留个人授权。
