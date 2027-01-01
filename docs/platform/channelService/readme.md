## channelService · 聊天渠道服务

空间管理员在 **设置 → 连接与执行 → 聊天渠道** 添加钉钉或飞书应用。每个启用的渠道通过独立子进程建立出站长连接，按渠道规则接收群聊文本。每个命中的群在「探索」里对应一个独立会话。

**同步内容对空间内所有成员可见。** 先核对群成员和空间成员的可见范围，再启用同步。外部发言人保留平台身份，无需创建 AgentUse 用户。消息中的 @ 不会启动智能体，站内发言也不会回传到群。

### 接入与验证

1. 在平台配置自建应用，将机器人添加到目标群。Server 需要能访问平台的 HTTPS 和 WebSocket 服务，无需开放公网回调地址。
   - **飞书** 在应用中开启机器人，通过长连接订阅[接收消息](https://open.feishu.cn/document/server-docs/im-v1/message/events/receive)事件 `im.message.receive_v1`。申请所需的群消息权限。按群名匹配还需要读取群信息，显示人名需要相应的通讯录权限。
   - **钉钉** 为企业内部应用开启[机器人接收消息](https://opensource.dingtalk.com/developerpedia/docs/learn/bot/appbot/receive/)，选择 Stream 模式。Server 订阅 `/v1.0/im/bot/messages/get`。群内通常只投递 @ 机器人的消息。
2. 添加渠道，填写名称、平台、App ID（钉钉的 AppKey）和 App Secret。添加包含及排除规则，确认范围后勾选「创建后启动同步」并保存。
3. 等状态变为「已连接」后，在符合规则的群里发一条机器人有权接收的文本。渠道创建人可在「探索」收件箱打开对应会话，核对群名和带「外部消息」标记的发言人。
4. 如未看到消息，先检查连接状态、机器人是否在群、应用发布范围、事件订阅和群名读取权限，再检查排除规则。连接中断时渠道进程自动重连。

仅处理平台实际投递的新群聊文本。当前不导入历史、私聊、附件、编辑或撤回事件。暂停期间的消息不会主动补拉。

### 进程管理

点击渠道旁的「进程」进入[节点](../nodeService/readme.md)，可启动、停止或重启，并查看进程日志和操作记录。`status.nodeRef` 指向节点名称，`status.phase` 表示进程状态，`status.state` 表示平台连接状态。进程运行时可能仍在等待连接或重试。若凭据无法解密，进程将暂停重试。请重新保存凭据，或恢复正确的 Server 密钥并重启。

`spec.enabled` 映射到节点的期望状态。保存配置会重启运行中的进程，已停用的渠道保持停用。启停和重启会使旧表单的版本失效。删除渠道会停止并移除所属进程节点。

Server 通过私有管道下发应用凭据和规则。渠道进程过滤群消息，Server 再次校验来源和规则，写入成功后才向进程确认。进程没有独立的数据库连接。

### 同步规则

下面的渠道会接收「研发一组」，排除「研发测试群」，忽略「运营群」。示例默认停用，密钥占位符需在创建时替换。

```yaml
apiVersion: agentuse.net/v1
kind: Channel
metadata:
  namespace: default
  name: company-feishu
spec:
  platform: feishu
  config:
    appId: cli_example
  credentials:
    appSecret: "<app-secret>"
  enabled: false
  syncRules:
    - action: include
      field: chat_name
      operator: starts_with
      value: 研发
    - action: exclude
      field: chat_name
      operator: contains
      value: 测试
```

- `include` 任一命中即可，`exclude` 命中始终优先。空列表不接收任何消息，非空列表至少有一条包含规则，最多 100 条。
- `chat_id` 和 `chat_name` 支持 `eq`、`starts_with`、`ends_with`、`contains`，区分大小写。要接收所有授权群，使用 `chat_type eq group`，可再指定排除项。
- 群名未知时按群 ID 仍可命中。如果必须读取群名才能判断，读取失败时暂停处理该消息，显示「无法读取群名」并向平台返回失败。是否重投取决于平台。成员名称不可用时显示其平台 ID。
- 每条新消息重新匹配。群改名或调整规则后，停止匹配的群保留历史，再次命中时继续原会话。手动修改过的会话标题保留。

### 数据与权限

| 存储 | 职责 |
| --- | --- |
| `v2_channels` | 新增的唯一业务表。保存空间、创建人、平台、应用 ID、加密凭据、进程节点 `node_id` 及 `sync_rules`。同一平台的应用 ID 在同一 Server 只安装一次。 |
| `v2_conversations` | `channel_id`、`external_chat_id`、`external_chat_type`、`external_chat_name` 记录来源。按空间、渠道 ID 和外部群 ID 唯一定位顶层会话。 |
| `v2_messages` | `source=channel`、`author_role=external`。记录 `external_message_id`、`external_sender_id`、`external_sender_name` 和原发送时间 `external_created_at`（Unix 秒）。 |

渠道创建人须保留空间管理员权限。接收时在同一事务中检查空间、启用状态、版本、规则和创建人权限，再交给[会话服务](../conversationService/readme.md)创建或复用会话、追加消息并投递[收件箱](../inboxService/readme.md)。会话内按外部消息 ID 去重，重复投递不会重复计未读。平台提供引用消息 ID 且原消息已同步时，写入 `reply_to_message_id`。时间线按本地 `seq` 排序。

### 管理接口

空间管理员使用 `/apis/agentuse.net/v1/namespaces/{namespace}/channels` 列举和创建渠道，在 `/{name}` 子路径读取、更新或删除。`PUT` 需要最新的 `metadata.resourceVersion`，`DELETE` 可带 `preconditions.uid`。名称、平台和应用 ID 创建后固定。

`spec.credentials.appSecret` 只写，更新留空沿用原值。服务端加密存储，读取及导出均省略凭据。停用后可原地恢复，删除会移除渠道和凭据并保留已有会话。重新创建同名渠道会分配新 ID，后续群消息进入新会话。
