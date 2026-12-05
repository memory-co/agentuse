# Issue 和协作会话

[事项使用说明](issues/use/readme.md)与应用内的事项帮助共用正文。

从「Issues」创建 Issue，可先记录标题、目标和验收标准。从「探索」开始的 Conversation 也可以独立使用。需要结合两者时，在 Issue 里选择已有会话或新建会话并绑定，也可以在完整会话里输入 Issue 编号绑定。双方各自最多绑定一次，同一对重复提交会返回原关联。绑定限于同一工作区和所有者。

绑定后，Issues 右栏可在正文和简版对话之间切换。完整会话从「探索」打开，提供运行详情、子会话与文件。同一条会话接收两个视图发出的消息。Issue 时间线展示协调 Agent 发布的 Update，每条 Update 都带来源消息链接。

## 正文和状态

「正文版本」可以查看先前确认的目标和验收标准。每次正文实际变化生成一版。标题、状态、子 Issue 和 Updates 分别保存在各自的记录中。

关闭已绑定会话的 Issue 时，会话的执行须处于空闲或已完成状态。独立 Issue 可直接关闭。关闭后的会话可以补充备注或接收在途回报，继续派活前先重开 Issue。Agent 委派的执行子会话仍按各自的轮次审核。子 Issue 可自行绑定会话。

删除已绑定的 Issue 或会话会同时清理这对记录。直接子 Issue 会保留记录，并移到 Issue 根列表。

## 协调 Agent

升级 Server 和执行协调任务的 Client 后，活动的根协作 run 中可执行以下命令。相关 Issue 由当前会话的绑定确定。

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

v4 从空库启动。此前版本的 Issue、会话和关联需要在 v4 重新创建。

[Issue 设计](../../designs/v3/server-issue.md)
