## pageService · Page service

Open **Pages → New page**, edit the device example or upload a `.jsx` file, preview and save a draft or publish it. Viewers can change the time range, refresh every 30 seconds, inspect data points and export a report. The built-in `agentuse` source is ready to use.

**Pages** lists all pages you can read. Filter by publication status, creator or sharing scope, then save a personal or shared [view](../viewService/readme.en.md). Sharing a view shares its filters and keeps page permissions intact.

On desktop, select a row to view the dashboard or edit an unpublished draft in the right pane. Select **Maximize** in the upper right to fill the workspace or **Restore** to return to the split view. Both layouts keep your time range, refresh setting and unsaved edits. Select **Close** to return to the filtered list.

```jsx
import { Page, Grid, Stat, TimeSeries, Table } from "@agentuse/ui"
import { query } from "@agentuse/data"

export default async function Overview({ title = "Devices" }) {
  const cpu = await query("agentuse", "agentuse_device_cpu_used_cores")
  return (
    <Page title={title}>
      <Grid columns={12}>
        <Stat span={6} title="Online" query="sum(agentuse_device_online) or vector(0)" />
        <Stat span={6} title="Reporting CPU" value={cpu.length} />
        <TimeSeries title="Cores in use" query="agentuse_device_cpu_used_cores" />
        <Table data={cpu.map(r => ({device: r.device_id, cores: r.value}))} />
      </Grid>
    </Page>
  )
}
```

### Rendering

![JSX to interactive pages and reports](./architecture.svg)

1. [fileService](../fileService/readme.en.md) versions `index.jsx`. Rendering a temporary file skips persistence.
2. [esbuild](../../../server/internal/service/page/compiler.go) transforms JSX to JavaScript, caching up to 32 compiled scripts by source digest. Define functions, conditionals, loops and async components in one file. Available modules are `@agentuse/ui`, `@agentuse/data` and React JSX runtime entry points.
3. [QuickJS](../../../server/internal/service/page/runtime.go) runs the script in a fresh server-side WASM instance. A query function provides data access. The guest lacks DOM, network APIs and access to host directories. Go validates the resulting tree, field types and sizes.
4. The browser receives data and renders interactive HTML with [React](../../../server/frontend/src/components/PageTree.tsx) and ECharts. Scripts stay on the server. Event callbacks, React state hooks, raw HTML and arbitrary packages are unsupported.
5. The [exporter](../../../server/internal/service/page/export.go) draws SVG from the same structure and can rasterize it to PNG or a single-page PDF without a browser. Exports query the selected interval again and have their own layout. Tables show the rows that fit. The image includes Noto CJK. For standalone installations, set `AGENTUSE_PAGE_FONT` to a suitable font path.

### Components and data

Use `Page`, `Section`, `Card` and `Text` for content. A `Grid` defaults to 12 columns with child `span`. A `Row` shares space equally. Narrow screens stack panels. `Stat` and `Gauge` accept a `value` or a query. `TimeSeries`, `BarChart`, `PieChart` and `Table` accept `query` or `data` rows. Use Unix milliseconds for the `time` column, numbers for series and strings for categories. A chart can contain several `<Query datasource="metrics" expr="up" legend="Up" />` children.

```jsx
import { Page, PageEmbed, Table } from "@agentuse/ui"
export default ({ region = "cn" }) => (
  <Page>
    <PageEmbed name="overview" version={1} params={{ title: "Status" }} />
    <Table datasource="orders" params={{ region }}
      query="SELECT created_at, amount FROM orders WHERE $__timeFilter(created_at) AND region=$region" />
  </Page>
)
```

- `query(code, expression, {range, params})` returns rows including Prometheus labels, `time` and `value`. `timeRange.from/to` are Unix seconds. `TimeSeries` uses a range query by default. Other metric panels use instant queries. Read string parameters through component props or `usePageProps()`.
- Select [data assets](../assetService/readme.en.md) to pin their IDs and versions, then reference them by code. External PostgreSQL, MySQL and Prometheus need administrator approval of descriptor digests and templates. The built-in source uses [metricService](../metricService/readme.en.md) and the viewer’s visible devices. HTTP API sources remain a TODO.
- `PageEmbed` follows the active publication by default. Each page in the namespace keeps its own pins and checks viewer access. Cycles are rejected. Limits include 5 levels, 16 documents, 500 output nodes and 64 queries. Each document gets 256 KiB source, 32 MiB JS heap and a 5-second deadline. A render has 15 seconds and 4 MiB of combined query and output data. Up to four renders can run concurrently. Identical queries are cached within a render.

### Storage and API

`pages` records ownership, latest version and publication pointer. `page_assets` pins dependencies and `page_publications` records published revisions. Use up to 63 lowercase letters, digits and interior hyphens. The name `render` and prefix `x-` are reserved. Pages start with owner access. [Resource permissions](../permissionService/readme.en.md) let viewers see the published page, users read published source and editors write drafts, publish and roll back. Only owners and namespace administrators can manage grants or delete pages. Rolling back moves the publication pointer. Previously published versions remain available for explicit embeds.

Prefix requests with `/apis/agentuse.net/v1/namespaces/{namespace}`. The UI and SDK use `Accept: application/vnd.agentuse.dto+json`. For kubectl use `agentuse.net/v1` kind `Page` with `spec.title`, `source`, `access`, `publish` and optional `assets`. Supported commands include get, apply and delete.

| Operation | Path |
| --- | --- |
| List or create | `GET /pages` accepts optional JSON filter groups in `filters`. Create with `POST /pages` |
| Metadata | `GET /pages/{name}` |
| Sharing | `GET /pages/{name}/access`, `PUT /pages/{name}/access` |
| Read or save | `GET /pages/{name}/source?version=1`, `PUT /pages/{name}/source`. Pass `base_version` on update. Conflicts return 409 |
| History and publication | `GET /pages/{name}/versions`, `POST /pages/{name}/publish` with `version` and `base_version` |
| Render | `GET /pages/{name}/render?format=png&width=1200&var-region=cn` or `POST /pages/render?format=json` with `name` or `source`, optional `assets`, `params`, `from`, `to` and `width` |
| Delete | `DELETE /pages/{name}` |

The default interval is one hour and the maximum is 31 days. Formats are json, svg, png and pdf. Set `AGENTUSE_SERVER` and `AGENTUSE_TOKEN`. Use a new output file. For temporary JSX repeat `--asset ID@VERSION` to bind external sources.

```sh
agentuse client page render overview --workspace default --from now-7d --output report.pdf
agentuse client page render report.jsx --workspace default --param region=cn --output preview.png
```

### Agent delivery and provenance

When the Client initializes a native session it supplies page commands, a JSX example and assigned data source codes in the instructions. The daemon forwards local context requests over IPC. The Server verifies the active Run credential, workspace membership and execution identifiers. JSX never receives credentials.

```sh
agentuse harness context page list
agentuse harness context page save report.jsx --name report --title "Report" --publish
agentuse harness context page save report.jsx --name report --title "Report" --base-version 1 --publish
```

- Saves default to private drafts. Use `--publish` to publish the new version. A Run may grant view-only access when creating a page. For example, `--access '[{"subject":{"kind":"NamespaceMembers"},"role":"viewer"}]'` lets all namespace members view published versions. Omit `--access` on updates to retain the current grants. Use the latest `version` from the list as `--base-version`. Conflicts return 409.
- Runs act as the conversation owner with ordinary member privileges. Lists and updates are scoped to pages created by the same conversation and owner in the current workspace. The Server renders the JSX with default parameters before saving and pins the queried sources. Each query requires an assigned asset version, including the built-in source. Runs cannot read saved source or preview other pages via `PageEmbed`.
- The Server records the creating conversation and Run in `pages.conversation_id` and `pages.run_id`. A child retains its own conversation ID. Edits, publication and rollbacks preserve this origin. Existing pages and direct browser, user CLI or kubectl creations have no conversation origin. Open the source conversation in a new tab from the list or detail header.
- Share the `page_path` returned by save or list, for example `/default/page/report`. For a one-off file, use `agentuse harness context page render report.jsx --output report.png` and `agentuse harness context attachment upload report.png`. Rendering alone creates no page.
