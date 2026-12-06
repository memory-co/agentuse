# Server CLI：agentuse-server

`agentuse-server start` 启动中心服务，提供管理页面、HTTP API 和 Client WebSocket 入口。`login`、`user` 命令通过 HTTP 管理运行中的服务，可以在能访问 Server 的其他机器上执行。

## 快速开始

`install.sh` 安装完成后可填写管理员邮箱和密码来启动 Server。直接回车或没有交互终端时只安装程序，稍后在服务主机上运行。

```bash
agentuse-server start --admin-email you@example.com
```

默认监听 `:8080`，数据库位于 `~/.agentuse/server.db`。首次启动时使用实际管理员邮箱。打开 `http://localhost:8080`，用邮箱和日志中的一次性密码登录。CLI 使用日志中单独打印的 API 令牌。

安装时设置密码后，可直接用管理员邮箱和该密码登录。再次安装并输入新密码时，脚本会停止自己管理的进程，设置新密码后重启。旧密码和浏览器会话失效。

脚本管理的 PID 位于 `~/.agentuse/server.pid`，日志位于 `~/.agentuse/server.log`，上次日志保留为 `server.log.previous`。后台进程读取 `~/.agentuse/settings.yaml` 和当前 `AGENTUSE_*` 环境配置；它不是开机自启服务。由 systemd、容器或其他方式启动的既有 Server，需要先通过原管理方式停止，再选择脚本后台启动；脚本不通过端口号或进程名强行终止其他服务。

密码至少 8 个字符，最多 72 字节，且不能含控制字符。

`start` 在前台持续运行。另开终端，保存管理命令使用的地址和管理员令牌：

```bash
agentuse-server login --server http://localhost:8080 --token ut_替换为管理员令牌
agentuse-server user create alice --email alice@example.com --id alice
agentuse-server user list
```

创建用户会输出登录地址、邮箱、一次性密码和 API 令牌。执行设备的注册与启动见 [Client CLI](../client/cli.md)。

生产部署可显式指定持久化目录和用户访问的地址：

```bash
agentuse-server start \
  --addr :8080 \
  --admin-email you@example.com \
  --public-url https://agentuse.example.com \
  --db /srv/agentuse/server.db \
  --files-dir /srv/agentuse/files \
  --dist /opt/agentuse/dist
```

## 命令一览

| 命令 | 作用 |
|---|---|
| `agentuse-server start` | 启动服务 |
| `agentuse-server login` | 验证管理员身份并保存管理凭据 |
| `agentuse-server user create USERNAME --email EMAIL` | 创建用户 |
| `agentuse-server user list` | 列出用户 |
| `agentuse-server user token USER_ID` | 重置用户 API 令牌 |
| `agentuse-server help` | 查看命令一览 |
| `agentuse-server version` | 显示版本 |
| `agentuse-server upgrade` | 异步升级 Server 到 GitHub 最新正式版；`--wait` 等待结果 |
| `agentuse-server upgrade check / status / history` | 查询最新版本、升级进度及历史记录 |

参数支持 `--flag value`、`-flag value` 和 `--flag=value`。布尔参数直接写 `--json`、`--reset-admin-token` 即可。`user create` 和 `user token` 的主对象放在参数之前，其他命令按下文示例使用。

## start

Server 升级操作见[自升级文档](upgrades.md)，复用 `login` 保存的管理员凭据。

```bash
agentuse-server start [参数]
```

Server 启动时自动读取 `~/.agentuse/settings.yaml`，支持 `public_url` 和设备通信的 `security` 设置。文件可按需创建，填写用户和 Client 实际访问的地址，例如 HTTPS 反向代理的域名：

```yaml
public_url: https://agentuse.example.com
security:
  ws_encryption: true
  prepare_timeout: 30m
  run_timeout: 24h
```

设备 WS 内层 TLS 1.3 默认开启，外层为 HTTP 或 HTTPS 都可使用。已有 HTTPS/WSS 的部署可设 `ws_encryption: false`；此时公开地址必须为 HTTPS，Client 仍校验实际 WSS。准备窗口默认 30 分钟，run 授权默认 24 小时；期限不会因心跳、补充输入或重连延长。浏览器不使用设备证书。

Server 的私有 CA、通道身份及 HMAC 签名材料持久保存在 `~/.agentuse/security/`；备份和多实例部署必须同时保留或共享该目录及数据库。已经注册的证书设备升级后可继续连接。待注册的旧安装码需要在页面重置后换成设备私钥。

修改后重启 Server 生效。公开地址的优先级为：`--public-url` → `AGENTUSE_PUBLIC_URL` → `settings.yaml` 的 `public_url` → 本机监听地址。参数和环境变量只覆盖本次启动，不改写文件。文件不存在时使用默认值；YAML 格式错误或出现未知字段时会报错并指出文件路径。

其余启动参数的优先级仍为命令行参数 → 对应环境变量 → 默认值。

| 参数 | 环境变量 | 默认值 | 说明 |
|---|---|---|---|
| `--addr` | `AGENTUSE_ADDR` | `:8080` | HTTP 监听地址，兼用于 WebSocket |
| `--db-driver` | `AGENTUSE_DB_DRIVER` | `sqlite` | 数据库类型：`sqlite`、`mysql`、`postgres` |
| `--db` | `AGENTUSE_DB` | `~/.agentuse/server.db` | SQLite 文件路径或所选数据库 DSN；SQLite 的 `:memory:` 为临时库 |
| `--public-url` | `AGENTUSE_PUBLIC_URL` | `settings.yaml` 中的 `public_url`，否则本机监听地址 | 用户和 Client 访问 Server 的公开地址，反向代理部署时填代理的完整地址，如 `https://agentuse.example.com` |
| `--dist` | `AGENTUSE_DIST` | `~/.agentuse/dist` | 各平台 Client 二进制所在目录 |
| `--attachment-max-bytes` | `AGENTUSE_ATTACHMENT_MAX_BYTES` | `104857600`，100 MiB | 单个附件的最大字节数 |
| `--attachment-conversation-max-bytes` | `AGENTUSE_ATTACHMENT_CONVERSATION_MAX_BYTES` | `1073741824`，1 GiB | 每个会话全部附件的最大总字节数 |
| `--files-backend` | `AGENTUSE_FILES_BACKEND` | `local` | 会话文件和 skill 包的存储后端：`local` 或 `s3` |
| `--files-dir` | `AGENTUSE_FILES_DIR` | `~/.agentuse/files` | `local` 后端的根目录 |
| `--s3-endpoint` | `AGENTUSE_S3_ENDPOINT` | 空 | S3 兼容服务地址；省略时使用 AWS S3 默认地址 |
| `--s3-bucket` | `AGENTUSE_S3_BUCKET` | 空 | S3 bucket，使用 `s3` 后端时必填 |
| `--s3-region` | `AGENTUSE_S3_REGION` | `us-east-1` | S3 region |
| `--s3-prefix` | `AGENTUSE_S3_PREFIX` | 空 | S3 对象前缀 |
| `--admin-email` | `AGENTUSE_ADMIN_EMAIL` | 空 | 首次启动时必填，用来创建管理员账号 |
| `--reset-admin-token` | — | `false` | 启动时重置最早创建的管理员的 API 令牌并打印新令牌 |
| `--admin-password-stdin` | — | `false` | 从标准输入设置首位管理员的网页登录密码，与 `--reset-admin-token` 互斥 |
| `--pid-file` | — | 空 | 保存服务进程 PID，正常退出时删除；安装脚本用它定位自己管理的 Server |
| `--self-upgrade` | — | `true` | 允许 Server 原地替换二进制；容器镜像的默认启动参数为 `--self-upgrade=false` |

两个附件容量参数必须是正整数，单位为字节。

公开地址由后端启动配置统一决定，控制登录链接、设备安装命令、`setup.sh` 中的下载和注册地址，以及登录 cookie 的 HTTPS 属性。前端直接展示后端返回的安装命令；Host、Origin、Referer 和代理转发头不会改变公开地址。未配置时固定使用启动时的本机监听地址，例如 `http://localhost:8080`；使用域名、局域网地址或 HTTPS 反向代理时应在 `settings.yaml` 中配置公开地址，也可通过参数或环境变量提供。

登录管理页面后，可在新建或重置设备时复制注册命令。将命令粘贴到目标终端运行，即可安装 Client、注册设备并启动后台服务。管理入口支持 HTTP 和 HTTPS，反向代理可通过 HTTP 转发到 Server。Client 可连接配置的 HTTP 地址，使用注册命令中的 Server CA 指纹验证内层 TLS。

也可以在启动时交互设置密码，标准输入仅用于这次设置，后续普通启动保留数据库中的凭据：

```bash
read -r -s -p '管理员密码: ' ADMIN_PASSWORD; printf '\n'
printf '%s' "$ADMIN_PASSWORD" | agentuse-server start --admin-email you@example.com --admin-password-stdin
unset ADMIN_PASSWORD
```

### Client 二进制分发

Server 的 `/setup.sh` 从 `--dist` 目录提供对应平台的 Client。目录中的文件名应为：

```text
agentuse-linux-amd64
agentuse-linux-arm64
agentuse-darwin-amd64
agentuse-darwin-arm64
```

仓库根目录的 `install.sh` 默认把这些文件安装到 `~/.agentuse/dist`。从源码部署时，运行 `make dist`，再用 `agentuse-server start --dist dist` 指定构建产物。缺少平台文件会在启动日志中显示，该平台的自动安装下载会失败。

### S3 存储

S3 后端读取 `AWS_ACCESS_KEY_ID` 和 `AWS_SECRET_ACCESS_KEY`。这两个环境变量以及 bucket 都是必需的：

```bash
export AWS_ACCESS_KEY_ID="替换为访问密钥 ID"
export AWS_SECRET_ACCESS_KEY="替换为访问密钥"

agentuse-server start \
  --files-backend s3 \
  --s3-endpoint https://s3.example.com \
  --s3-bucket agentuse \
  --s3-region us-east-1 \
  --s3-prefix production
```


### 启停与数据库

`start` 在前台运行，通过 `Ctrl+C` 或 `SIGTERM` 停止。长期部署可由 systemd、容器或其他进程管理器托管。

Server 默认使用 SQLite，也支持 MySQL、PostgreSQL，均无需 CGO。启动时通过 gormigrate 执行未完成的结构迁移。v4 的基线为 `0001_v4_schema`，首次部署使用空库和新的文件存储位置，再重新创建资源和注册设备。详见[数据库配置与升级](database.md)。

数据库与会话文件、Skill 包需一起规划备份；文件后端位于 `--files-dir` 或配置的 S3 空间。仅备份 SQLite 不包含文件字节。

## 管理命令的地址与凭据

`user create`、`user list`、`user token` 逐项按下列优先级选择服务地址和管理员令牌：

1. `--server`、`--token` 参数。
2. `AGENTUSE_SERVER`、`AGENTUSE_TOKEN` 环境变量。
3. `login` 保存的配置文件。

| 公共参数 | 默认值 | 说明 |
|---|---|---|
| `--server URL` | 按上述优先级选择 | Server 地址 |
| `--token TOKEN` | 按上述优先级选择 | 管理员 API 令牌 |
| `--config FILE` | `~/.agentuse/server-cli.json` | 管理凭据文件 |

这些参数用于管理命令，`start` 的配置由启动参数和环境变量提供。

可以仅使用环境变量：

```bash
export AGENTUSE_SERVER="https://agentuse.example.com"
export AGENTUSE_TOKEN="ut_替换为管理员令牌"
agentuse-server user list --json
```

## login

```bash
agentuse-server login \
  --server https://agentuse.example.com \
  --token ut_替换为管理员令牌
```

| 参数 | 默认来源 | 说明 |
|---|---|---|
| `--server` | `AGENTUSE_SERVER` | Server 地址，必填 |
| `--token` | `AGENTUSE_TOKEN` | 管理员 API 令牌，必填 |
| `--config` | `~/.agentuse/server-cli.json` | 写入的管理凭据文件 |

`login` 调用 `GET /api/me` 验证令牌和管理员角色，再以 `0600` 权限保存地址与令牌。它的地址和令牌来自参数或环境变量。

使用独立配置文件：

```bash
agentuse-server login --server https://agentuse.example.com \
  --token ut_替换为管理员令牌 --config ./admin.json
agentuse-server user list --config ./admin.json
```

## user create

```bash
agentuse-server user create USERNAME --email EMAIL [参数]

agentuse-server user create alice --email alice@example.com --id alice --role user
agentuse-server user create operator --email operator@example.com --role admin
```

`USERNAME` 放在 `--email`、`--id`、`--role` 和管理公共参数之前。

| 参数 | 默认值 | 说明 |
|---|---|---|
| `--email` | 必填 | 登录邮箱，实例内唯一 |
| `--id` | 自动生成 UUID | 用户 ID，可使用自己业务系统的 ID；最长 128 字符，允许字母、数字及 `. _ - : @` |
| `--role` | `user` | `user` 或 `admin` |

用户名必须非空且唯一，显式指定的 ID 也必须唯一。成功后输出用户信息、一次性密码、登录地址和 API 令牌。

## user list

```bash
agentuse-server user list
agentuse-server user list --json
```

默认输出包含 ID、用户名、角色和创建时间的表格。`--json` 输出用户对象数组，便于脚本处理。

## user token

```bash
agentuse-server user token USER_ID [管理公共参数]

agentuse-server user token alice
```

重置指定用户的 API 令牌。旧令牌立即失效。`USER_ID` 放在管理公共参数之前。

若管理员令牌丢失，可停止服务后运行：

```bash
agentuse-server start --reset-admin-token
```

如果原来使用自定义数据库等启动参数，重启时继续传入相同参数，确保操作的是原数据库。

## 帮助、输出与退出码

```bash
agentuse-server help
agentuse-server start --help
agentuse-server version
```

`help` 也可写为 `-h` 或 `--help`；`version` 也可写为 `-v` 或 `--version`。这些是程序后的第一个参数，例如 `agentuse-server --version`。

| 退出码 | 含义 |
|---|---|
| `0` | 命令成功或显示帮助 |
| `1` | 连接、鉴权、存储或其他执行错误 |
| `2` | 命令或参数用法错误 |

管理命令的结果写入 stdout；错误写入 stderr。启动日志写入 stderr。脚本读取用户列表时使用 `user list --json`。

## API 文档

启动 Server 并登录后，访问：

| 路径 | 内容 |
|---|---|
| `/api/docs` | Huma 交互文档，可直接调试接口 |
| `/api/openapi.json` | OpenAPI JSON |
| `/api/openapi.yaml` | OpenAPI YAML |
| `/api/schemas/{schema}.json` | JSON Schema |

文档入口接受用户 cookie 或用户 Bearer token。各业务接口可用的用户令牌、设备密钥及权限范围在生成文档中分别列出。

## 对话协作

在页面创建 conversation，选择单体模式或协作模式。协作 Agent 通过执行环境中的 `context conversation` 拆分任务，子会话整轮执行结束后，Server 自动通知创建者，协调者按来源会话与轮次读取结果；无需额外的 Server 管理命令。

接口、来源权限和 SDK 用法见 [Conversation](conversations.md)，AI 命令见 [Client CLI](../client/cli.md#对话协作)。
