## permissionService · 资源权限

> 在[节点](../nodeService/readme.md)与[入口](../ingressService/readme.md)草案中，节点查看、执行器使用、创建子节点和对外发布分别授权。跨空间登记和承载关系不自动授予权限。下文为当前规则。

智能体、设备、资产、页面和设备端口共用一套 `access` 授权。新建时默认仅所有者可用，授权对象可以是指定成员或整个空间。网页、API 和 YAML 读写同一份授权。

### 1. 角色如何生效

| 资源 | `viewer` 仅查看 | `user` 可使用 | `editor` 可编辑 |
| --- | --- | --- | --- |
| 智能体 | 名称、说明和版本号 | 在自己的会话中调用，查看最近执行 | 查看配置和历史，发布新版本 |
| 设备 | 查看设备信息和执行器状态 | 同仅查看 | 修改设备名称 |
| 资产 | 基本信息 | 读取版本、预览、下载、绑定或查询 | 发布新版本 |
| 页面 | 浏览已发布的页面 | 读取已发布的源码 | 读写草稿、发布、回退 |
| 设备端口 | 查看启用的端口信息 | 打开预览，访问应用提供的接口 | 启停、改名、调整有效期 |

每个角色包含左侧角色的能力。个人授权和空间授权同时生效时取较高角色。例如，空间成员都有 `user` 权限时，给 Alice 设置 `viewer` 仍然允许她使用资源。成员退出空间时，系统会删除给该成员的个人授权。

所有者由资源记录确定，`owner` 不能通过授权转让。所有者和空间管理员可以管理共享和删除资源。只有设备登记人可以管理端口授权、创建或删除端口、更改目标。管理员不能代为访问。设备重置、升级和执行仍按各自操作校验权限。

### 2. 用 YAML 共享

下面的页面允许空间成员浏览已发布的版本，并允许 Alice 编辑草稿。`User.name` 填空间成员的用户 ID。`NamespaceMembers` 代表资源所在空间，省略 `name`。

```yaml
apiVersion: agentuse.net/v1
kind: Page
metadata:
  name: weekly
  namespace: default
spec:
  title: 周报
  publish: true
  source: |
    import { Stat } from "@agentuse/ui"
    export default <Stat value={42}/>
  access:
    - subject: {kind: NamespaceMembers}
      role: viewer
    - subject: {kind: User, name: alice}
      role: editor
```

省略 `access` 会保留已有授权，显式写 `access: []` 会取消全部共享。只改授权不会生成内容版本。已有资产和设备端口支持通过 `spec.access` 更新授权，上传内容和端口配置使用各自的业务接口。

```sh
kubectl -n default get page weekly -o yaml
kubectl -n default patch page weekly --type=merge -p '{"spec":{"access":[]}}'
kubectl -n default get deviceports
kubectl -n default patch deviceport PORT_ID --type=merge -p '{"spec":{"access":[{"subject":{"kind":"User","name":"alice"},"role":"user"}]}}'
```

### 3. 网页和 API

在共享设置中选择空间角色或添加成员，确认后保存。新建表单中的授权会和资源一起提交。页面在标题栏提供共享入口，端口在设备详情的端口行提供入口。成员在「设备 → 共享给我的端口」可以找到获授权的服务，即使没有设备使用权。

资源前缀为 `/apis/agentuse.net/v1/namespaces/{namespace}/{resource}/{name}`。`resource` 取 `agents`、`devices`、`assets`、`pages` 或 `deviceports`。页面使用名称，设备端口使用端口记录 ID。

| 接口 | 行为 |
| --- | --- |
| `GET …/access` | 返回 `{"access":[…]}`，仅有权管理共享的人可以读取完整名单 |
| `PUT …/access` | 用同一结构整组替换，成功返回 204。空数组撤销。缺失字段、空值、重复主体、跨空间成员和未知角色均拒绝 |

创建时传 `access` 数组，资产上传的 multipart 表单用同名字段传 JSON 数组字符串。列表中 `access_role` 表示本人角色，`namespace_role` 表示全体成员的角色，`shared` 表示有显式授权。智能体、设备、资产和页面可按 `access` 筛选。`private` 匹配无授权，`shared` 匹配任何共享，`namespace` 匹配全空间可使用或可编辑。收录文件按 `conversation` 筛选。

### 4. 服务边界和数据

- [权限服务](../../../server/internal/service/permission/service.go)维护 [resource_permissions](../../../server/internal/database/models/resource_permissions.go)。空间、资源类型、资源标识、主体类型和主体标识共同唯一。页面标识使用空间内唯一的名称。业务服务在同一事务中提交资源和授权变更。
- [Scope、Allowed、GetRole 和 Can](../../../server/internal/service/permission/scope.go)负责查询范围和操作检查。先限制空间和授权，再筛选和分页。列表批量加载角色。提交后通知原有和新增的授权对象。
- 调用智能体不会授予对底层设备或资产的访问。派发时检查智能体所有者能否使用目标设备上的指定执行器。编辑者新增的依赖还须本人可用。已提交的任务及执行凭据受原有版本和时限约束。
- 收录文件继承来源会话权限，内置 `agentuse` 数据源由系统维护。页面使用访问者本人的[数据源权限](../assetService/readme.md)，只读成员不能访问未发布的源码。
- [设备上的执行器](../deviceService/readme.md)有独立授权，资源类型为 `deviceharnesses`，授权键为单个安装记录的 `id`。仅登记人可通过 `spec.harnesses` 或设备执行器接口在空授权和 `NamespaceMembers/user` 之间切换。共享设备信息不会授权执行。
- 端口和设备独立授权。预览可包含写操作，请仅分享给可信成员。撤销访问会使该成员的票据和预览会话失效并关闭数据流。手动转发的临时预览使用相同的授权格式，仅保存在代理内存中。Run 开启的临时端口由执行凭据和时限约束。
- [数据库初始化](../../../server/internal/database/0001_baseline.go)直接创建授权表。请使用新数据库，旧授权数据和旧筛选条件没有转换步骤。
