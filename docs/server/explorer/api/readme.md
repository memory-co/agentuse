## 接入一台执行设备

1. 打开 **设置 → 设备与 Harness**，创建设备并复制注册命令。
2. 在要执行任务的电脑上运行命令。Client 会连接到当前工作区，在线后会报告本机检测到的 Harness。
3. 启用所需的 Harness，再到 **Agent** 创建 Agent，选中对应设备和 Harness。回到探索就可以选择这个 Agent。

### 从自己的应用发起探索

先用工作区路径创建会话，再发消息。用可访问该工作区的账号令牌认证。将示例里的工作区、会话和 Agent ID 换成你的实际值。

- `POST /api/workspaces/{workspace_id}/conversations`，请求体可用 `{"mode":"single"}`。
- `POST /api/workspaces/{workspace_id}/conversations/{id}/messages`，请求体示例如下。

```json
{
  "prompt": "梳理这份材料中尚待确认的问题",
  "to_agent_ids": ["reviewer"]
}
```

[查看 API 文档](../../api.md)
