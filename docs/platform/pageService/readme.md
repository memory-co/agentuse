## pageService · 页面服务

页面是一份可版本化的 JSX 仪表盘。打开 **页面 → 新建页面**，粘贴或上传一个 `.jsx` 文件，预览后保存草稿或发布。查看者可以切换时间范围、每 30 秒刷新、查看数据点或下载报告。用下面的例子即可开始，内置数据源 `agentuse` 无需额外配置。

**页面** 默认列出当前账号可读的所有页面。按发布状态、创建人、共享范围筛选后，可保存为个人或公共[视图](../viewService/readme.md)。公共视图只共享筛选条件，页面权限不变。

在桌面端，点击列表行可在右栏查看仪表盘或编辑未发布的草稿。点击右上角的 **最大化** 可展开到整个工作区，点击 **还原** 回到分栏。切换布局会保留时间范围、自动刷新设置和编辑中的内容。点击 **关闭** 返回原来的筛选列表。

```jsx
import { Page, Grid, Stat, TimeSeries, Table } from "@agentuse/ui"
import { query } from "@agentuse/data"

export default async function Overview({ title = "设备概览" }) {
  const cpu = await query("agentuse", "agentuse_device_cpu_used_cores")
  return (
    <Page title={title}>
      <Grid columns={12}>
        <Stat span={6} title="在线设备" query="sum(agentuse_device_online) or vector(0)" />
        <Stat span={6} title="有 CPU 采样的设备" value={cpu.length} />
        <TimeSeries title="已用核数" query="agentuse_device_cpu_used_cores" />
        <Table title="当前值" data={cpu.map(r => ({设备: r.device_id, 核数: r.value}))} />
      </Grid>
    </Page>
  )
}
```

### 一份 JSX，两种输出

![从 JSX 到交互页面和报告](./architecture.svg)

1. [文件服务](../fileService/readme.md)保存 `index.jsx`。临时渲染直接提交源码，不创建页面或文件版本。
2. [esbuild](../../../server/internal/service/page/compiler.go)把 JSX 转为普通 JavaScript。按源码摘要缓存最多 32 份编译结果。单文件可定义函数组件、循环、条件和异步计算。模块限 `@agentuse/ui`、`@agentuse/data` 和 React 的 JSX 运行时入口。
3. [QuickJS](../../../server/internal/service/page/runtime.go) 在 Server 的 WASM 实例内执行。每份文档单独建实例，只通过查询函数访问数据。没有浏览器 DOM、网络客户端或宿主文件目录。服务端校验返回的组件、属性、字段类型和大小。
4. 浏览器拿到组件树和数据，使用 [React](../../../server/frontend/src/components/PageTree.tsx) 和 ECharts 渲染交互页面。用户脚本留在服务端。事件回调、React 状态钩子、任意 HTML 和第三方模块不在此接口内。
5. [导出器](../../../server/internal/service/page/export.go)从同一结构绘制 SVG，再生成 PNG 或单页位图 PDF，无需浏览器。导出重新查询同一时间窗口，布局和交互界面可能不同，长表格仅展示面板可容纳的行。独立安装时可用 `AGENTUSE_PAGE_FONT` 指定中文字体路径，官方镜像包含 Noto CJK。

### 组件与数据

| 组件 | 用法 |
| --- | --- |
| `Page`、`Section`、`Card`、`Text` | 包含标题、分组或纯文本。`Text` 用 `value` 或文本子节点 |
| `Grid`、`Row` | 默认 12 列，子项用 `span` 指定宽度。`Row` 默认均分，窄屏纵向排列 |
| `Stat`、`Gauge` | 用 `value` 或查询结果的当前数值。`Stat` 可指定 `unit` |
| `TimeSeries`、`BarChart`、`PieChart`、`Table` | 传入 `query` 或 `data` 行数组。时间列 `time` 用 Unix 毫秒，数字列为系列，字符串列可作分类 |
| `Query` | 可在同一图表内写多个查询，如 `<Query datasource="metrics" expr="up" legend="存活" />` |
| `PageEmbed` | 嵌入同一工作区已发布的页面，默认跟随发布版，可固定版本并传参 |

```jsx
import { Page, PageEmbed, Table } from "@agentuse/ui"

export default ({ region = "cn" }) => (
  <Page title="运营报告">
    <PageEmbed name="overview" version={1} params={{ title: "运行状态" }} />
    <Table title="订单" datasource="orders" params={{ region }}
      query="SELECT created_at, amount FROM orders WHERE $__timeFilter(created_at) AND region=$region" />
  </Page>
)
```

- `@agentuse/data` 的 `query(code, expression, {range, params})` 返回行数组，Prometheus 行包含标签、`time` 和 `value`。`timeRange.from/to` 是 Unix 秒。`TimeSeries` 默认执行区间查询，其余指标组件默认瞬时查询。参数是字符串，根组件通过 props 或 `usePageProps()` 读取。
- 在编辑器勾选外部[数据资产](../assetService/readme.md)，固定资产 ID 和版本，JSX 中用 `code` 引用。PostgreSQL、MySQL 和外部 Prometheus 需要管理员批准描述文件摘要和查询模板。内置源通过[指标服务](../metricService/readme.md)按查看者的设备范围查询。HTTP API 数据源留作 TODO。
- 嵌入时按当前查看者重新检查页面和数据源权限。子页面使用自己的数据源版本。禁止循环，最多 5 层、16 份文档、500 个输出节点、64 次查询。单份源码上限 256 KiB，JS 堆 32 MiB、执行期限 5 秒，整次渲染限 15 秒，查询和输出合计 4 MiB。并发渲染 4 个，同次渲染复用相同查询。

### 版本、接口与命令

`pages` 保存名称、所有者、最新版本和发布指针，`page_assets` 按页面版本固定依赖，`page_publications` 记录已发布版本。页面标识使用 1 至 63 位小写字母、数字和内部连字符，保留 `render` 和 `x-` 前缀。页面默认仅所有者可用。[资源权限](../permissionService/readme.md)控制共享。仅查看可浏览发布版，可使用能读取已发布源码，可编辑能读写草稿、发布和回退。只有所有者和空间管理员可管理授权和删除。已发布的历史版本仍可固定引用。回退移动发布指针，保留最新源码。

下表以 `/apis/agentuse.net/v1/namespaces/{namespace}` 为前缀。网页和 SDK 通过 `Accept: application/vnd.agentuse.dto+json` 获取业务对象。kubectl 使用 `agentuse.net/v1` 的 `Page`，支持 `get`、`apply`、`delete`。在 `spec` 填写 `title`、`source`、`access`、`publish` 和可选 `assets`。

| 操作 | 路径 |
| --- | --- |
| 列表、创建 | `GET /pages` 可用 `filters` 传入 JSON 条件组，创建使用 `POST /pages` |
| 页面元数据 | `GET /pages/{name}` |
| 管理共享 | `GET /pages/{name}/access`、`PUT /pages/{name}/access` |
| 读取、保存源码 | `GET /pages/{name}/source?version=1`、`PUT /pages/{name}/source`。更新传 `base_version`，冲突返回 409 |
| 历史、发布或回退 | `GET /pages/{name}/versions`、`POST /pages/{name}/publish`，传 `version` 和 `base_version` |
| 渲染 | `GET /pages/{name}/render?format=png&width=1200&var-region=cn` 或 `POST /pages/render?format=json`，传 `name` 或 `source`，可附 `assets`、`params`、`from`、`to`、`width` |
| 删除 | `DELETE /pages/{name}` |

默认最近一小时，最长 31 天，输出格式为 json、svg、png 或 pdf。普通用户设置 `AGENTUSE_SERVER` 和 `AGENTUSE_TOKEN`。输出文件须为新文件。临时 JSX 可重复传入 `--asset 资产ID@版本号` 指定外部数据源。

```sh
agentuse client page render overview --workspace default --from now-7d --output report.pdf
agentuse client page render report.jsx --workspace default --param region=cn --output preview.png
```

### 智能体交付与来源追踪

Client 在初始化原生会话时，把页面命令、JSX 示例和可用的数据源代码写入执行提示词。智能体在工作目录中调用 `context`，Client 守护进程通过本地 IPC 代理请求。Server 校验活动 Run 票据、工作区成员身份及请求中的执行标识。JSX 不接触令牌。

```sh
agentuse harness context page list
agentuse harness context page save report.jsx --name report --title "周报" --publish
agentuse harness context page save report.jsx --name report --title "周报" --base-version 1 --publish
```

- `save` 默认创建私有草稿。`--publish` 同时发布该版本。Run 创建页面时可通过 `--access '[{"subject":{"kind":"NamespaceMembers"},"role":"viewer"}]'` 允许空间成员查看发布版。Run 只能在创建时授予 `viewer`。更新时省略 `--access` 保留原授权，并指定 `list` 返回的最新 `version`。版本冲突返回 409。
- Server 以对话所有者的普通成员身份操作，按工作区、所有者和会话限制列举与更新范围。仅能操作本会话创建的页面。保存前在渲染沙箱中验证默认参数下的 JSX，按实际查询固定资产版本。包括内置源在内的查询都需要智能体已绑定对应版本。Run 无法读取已保存页面源码或使用 `PageEmbed` 预览其他页面。
- `pages.conversation_id` 和 `pages.run_id` 由 Server 根据首次创建时的执行身份写入。子会话创建的页面指向实际执行的子会话。编辑、发布和回退保留原始来源。历史页面及网页、普通用户 CLI、kubectl 直接创建的页面来源留空。列表和详情中的「来源对话」在新标签页打开对应对话。
- `save` 和 `list` 返回 `page_path`，例如 `/default/page/report`。让智能体将该路径作为可点击链接交付。若只需要文件，运行 `agentuse harness context page render report.jsx --output report.png` 和 `agentuse harness context attachment upload report.png`，临时渲染不创建页面。

[客户端命令示例](../../client/cli.md#保存和渲染页面)
