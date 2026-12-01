# UI 基础组件

本目录采用 shadcn/ui 官方 `base-nova` 组件，交互控件使用 Base UI，样式使用 Tailwind CSS 4。组件源码来自 `https://ui.shadcn.com/r/styles/base-nova/<组件名>.json`，许可证见 [LICENSE.md](LICENSE.md)。

- `components.json` 声明组件风格、别名和主题文件，`src/index.css` 定义 AgentUse 的主题变量和工作区布局。
- 业务页面从 `@/components/ui/*` 引用基础控件。弹窗通过 `DialogContent` 复用外观并设置各自的宽高，确认操作使用 `Confirm`。
- 使用 Base UI 的 `render` 复合触发器。React 18 下，`Button`、`Input` 和 `Textarea` 转发 ref 以支持定位和焦点。
- 命令列表沿用官方组件使用的 cmdk。深浅色跟随系统设置。

可在前端目录执行 `npx shadcn@latest add <组件名>` 新增组件。更新现有组件时保留 React 18 的 ref 转发、中文文案和移动端适配。
