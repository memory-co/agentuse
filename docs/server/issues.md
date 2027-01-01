# 问题和协作会话

[问题使用说明](issues/use/readme.md)与应用内的问题帮助共用正文。

从「问题」创建问题，可先记录标题、目标和验收标准。从「探索」开始的 Conversation 也可以独立使用。需要结合两者时，在问题里选择已有会话或新建会话并绑定，也可以在会话的条目页签选择 **自动创建**。如需使用已有问题，点击 **关联问题** 展开搜索框，按标题或编号搜索未关联会话的问题，选中后点击 **确认关联**。双方各自最多绑定一次，同一对重复提交会返回原关联。绑定限于同一工作区和所有者。

绑定后，问题右栏可在正文和简版对话之间切换。完整会话从「探索」打开，提供运行详情、子会话与文件。同一条会话接收两个视图发出的消息。问题时间线展示协调 Agent 发布的 Update，每条 Update 都带来源消息链接。

## 正文和状态

「正文版本」可以查看先前确认的目标和验收标准。每次正文实际变化生成一版。标题、状态、条目关联和 Updates 分别保存在各自的记录中。

关闭已绑定会话的问题时，会话的执行须处于空闲或已完成状态。独立问题可直接关闭。关闭后的会话可以补充备注或接收在途回报，继续派活前先重开问题。Agent 委派的执行子会话仍按各自的轮次审核。关联条目可各自绑定会话。

条目之间可建立双向弱关联。删除条目时隐藏记录并保留编号、正文与更新。绑定的会话按会话删除规则清理。

## 从会话自动创建条目

在条目页签选择智能体，点击 **自动创建**。页面切回对话并发送指令，由该智能体总结对话、生成标题和正文并执行 `agentuse harness context item create --title '标题' -- '正文'`。服务端同时创建条目并关联当前会话。创建失败时不会留下空条目。

命令固定为 `agentuse harness context item`。空间自定义的条目名称和代码只影响界面与业务路径。自动创建需要同时升级 Server 和 Client。

## 协调 Agent

升级 Server 和执行协调任务的 Client 后，活动的根协作 run 中可执行以下命令。相关问题由当前会话的绑定确定。

```sh
agentuse harness context item read
agentuse harness context item versions
agentuse harness context item read --version 2
agentuse harness context item messages
agentuse harness context item updates
agentuse harness context item publish --messages MESSAGE_ID -- "验收通过"
agentuse harness context item publish --messages MESSAGE_ID,REVIEW_MESSAGE_ID --update UPDATE_ID -- "补充复查结果"
```

正文修改使用 `agentuse harness context item edit-body --base-version N -- "新的正文"`。如果读到的版本已过期，重新读取后再决定是否提交。发布或修改 Update 时可以引用当前协作会话里已经保存的消息。

从 v1 升级时，按[离线迁移说明](database.md#结构版本)保留问题、会话和关联。

[问题设计](../../designs/v3/server-issue.md)
