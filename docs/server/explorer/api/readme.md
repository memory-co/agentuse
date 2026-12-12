## 接入一台执行设备

1. 打开左侧 **设备**，点击 **添加设备** 并复制注册命令。
2. 在要执行任务的电脑上运行命令。Client 会连接到当前工作区，在线后会报告本机检测到的 Harness。
3. 启用所需的 Harness，再到 **智能体** 页新建智能体，选中对应设备和 Harness。回到探索就可以选择这个智能体。

### 从自己的应用发起探索

先用工作区路径创建会话，再发消息。用可访问该工作区的账号令牌认证。将示例里的工作区、会话和 Agent ID 换成你的实际值。

两个请求都带上 `Accept: application/vnd.agentuse.dto+json`，`{namespace}` 填工作区标识。

- `POST /apis/agentuse.net/v1/namespaces/{namespace}/conversations`，请求体可用 `{"mode":"single"}`。
- `POST /apis/agentuse.net/v1/namespaces/{namespace}/conversations/{id}/messages`，请求体示例如下。

```json
{
  "prompt": "梳理这份材料中尚待确认的问题",
  "to_agent_ids": ["reviewer"]
}
```

[查看 API 文档](../../api.md)
