# 问题和协作会话

[问题使用说明](issues/use/readme.md)与应用内的问题帮助共用正文。

从「问题」创建问题，可先记录标题、目标和验收标准。从「探索」开始的 Conversation 也可以独立使用。需要结合两者时，在问题里选择已有会话或新建会话并绑定，也可以在完整会话里输入问题编号绑定。双方各自最多绑定一次，同一对重复提交会返回原关联。绑定限于同一工作区和所有者。

绑定后，问题右栏可在正文和简版对话之间切换。完整会话从「探索」打开，提供运行详情、子会话与文件。同一条会话接收两个视图发出的消息。问题时间线展示协调 Agent 发布的 Update，每条 Update 都带来源消息链接。

## 正文和状态

「正文版本」可以查看先前确认的目标和验收标准。每次正文实际变化生成一版。标题、状态、条目关联和 Updates 分别保存在各自的记录中。

关闭已绑定会话的问题时，会话的执行须处于空闲或已完成状态。独立问题可直接关闭。关闭后的会话可以补充备注或接收在途回报，继续派活前先重开问题。Agent 委派的执行子会话仍按各自的轮次审核。关联条目可各自绑定会话。

条目之间可建立双向弱关联。删除条目时隐藏记录并保留编号、正文与更新。绑定的会话按会话删除规则清理。

## 协调 Agent

升级 Server 和执行协调任务的 Client 后，活动的根协作 run 中可执行以下命令。相关问题由当前会话的绑定确定。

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

首次切换到 `0001_resource_inbox` 时使用空库。此前版本的问题、会话和关联需要重新创建。

[问题设计](../../designs/v3/server-issue.md)
