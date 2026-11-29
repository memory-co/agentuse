# Issue 和协作会话

从侧栏「Issue」创建 Issue，填写标题和已确认的目标或验收标准。Server 同时创建顶层协作会话。从「新会话」选择协作模式也会得到一个 Issue，可通过会话工具栏中的八位编号切换视图。

两个视图使用同一个消息编辑器。输入文字、选择收件人或附加文件后，发送的原文出现在 Conversation。Issue 时间线展示协调 Agent 审核交付结果后发布的 Update。每条 Update 都带会话原文链接，后续复查可以更新同一条记录。

## 正文和状态

「正文版本」可以查看先前确认的目标和验收标准。每次正文实际变化生成一版。标题、状态、子 Issue 和 Updates 分别保存在各自的记录中。

关闭 Issue 时，顶层会话的执行须处于空闲状态。关闭后的会话可以补充备注或接收在途回报，继续派活前先重开 Issue。Agent 委派的执行子会话仍按各自的轮次审核。新建子 Issue 会创建另一个独立的顶层协作会话。

从任一视图删除会同时清理 Issue 及其协作会话。直接子 Issue 会保留自己的独立会话，并移到 Issue 根列表。

## 协调 Agent

升级 Server 和执行协调任务的 Client 后，活动的根协作 run 中可执行以下命令。相关 Issue 由当前会话自动确定。

```sh
context issue read
context issue versions
context issue read --version 2
context issue messages
context issue updates
context issue publish --messages MESSAGE_ID -- "验收通过"
context issue publish --messages MESSAGE_ID,REVIEW_MESSAGE_ID --update UPDATE_ID -- "补充复查结果"
```

正文修改使用 `context issue edit-body --base-version N -- "新的正文"`。如果读到的版本已过期，重新读取后再决定是否提交。发布或修改 Update 时可以引用当前协作会话里已经保存的消息。

历史顶层协作会话升级后会获得 Issue。原会话的完成标记转换为对应的开关状态，已有消息留在会话里。历史单体会话继续使用原入口和状态。

[Issue 设计](../../designs/v3/server-issue.md)
