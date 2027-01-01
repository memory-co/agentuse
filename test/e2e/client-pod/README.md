# 用 kubectl 验证 Client 和 Codex 双容器节点

在已接入 AgentUse 的 Linux Docker 宿主机上执行。父节点 Client 需显式设置 `AGENTUSE_NODE_RUNTIMES=docker` 并重新启动。仅在信任 Server 和节点管理员的测试机开启此权限。测试使用 `default` 命名空间，需要能创建、管理并删除节点、Client、智能体和会话的用户。请用指向 AgentUse HTTPS 地址的专用令牌 kubeconfig，脚本仅支持系统信任的证书。

## 构建两个镜像

在仓库根目录执行。需要 Go、Node.js、Python 3.10+、Docker、kubectl，以及与宿主架构匹配的 Linux Codex 原生二进制。测试使用过 Codex CLI 0.179.0。如果通过 npm 安装，请将 `CODEX_BIN` 指向其内附的 ELF 文件，跳过 JavaScript 启动脚本。

```bash
make web && make dist
docker build -f client/Dockerfile -t agentuse-client:pod-test dist

export CODEX_BIN="$(command -v codex)"
file -L "$CODEX_BIN"
(
  set -eu
  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  cp test/e2e/client-pod/{Dockerfile,.dockerignore,bridge.py,harness.py} "$tmp/"
  cp -L "$CODEX_BIN" "$tmp/codex"
  docker build -t agentuse-codex:pod-test "$tmp"
)
docker pull registry.k8s.io/pause:3.10
```

已发布的 Client 镜像也可直接拉取，再打上 `agentuse-client:pod-test` 标签。harness 镜像仅供本测试本机构建，不发布，也无需复制 `~/.codex`。

## 运行

```bash
export KUBECONFIG=/path/to/agentuse-kubeconfig
kubectl get nodes.agentuse.net -n default
python3 test/e2e/client-pod/smoke.py worker-01
```

将 `worker-01` 替换成父节点的 `metadata.name`。脚本为每次测试生成独立名称，按以下步骤执行。

1. 用 `kubectl apply` 创建 [Node](node.yaml)。父节点 Client 在 Docker 中创建网络容器、harness 和 client。重复 apply 并比对两组容器 ID，确认没有重建。
2. 向 Server 申请绑定该节点 SN 的注册凭据，用 `docker exec -i` 从标准输入注册。凭据只在内存和 Client 私有 Profile 中处理，不写进 Node、镜像、命令行或共享卷。单独 apply YAML 时，Client 会等待注册。
3. 等待 Client 在线、Codex 可用，再 apply 一个指向该 Client 的测试智能体。创建会话，连续发送两条不同的随机标记，逐次核对 Run、执行者和会话回复。
4. 校验网络命名空间、共享工作目录双向读写和 Profile 隔离。退出时通过 API 删除测试资源，正常结束前检查网络容器、业务容器和卷均已回收。强制中断后可按输出中的随机名称检查遗留资源，节点 TTL 为 30 分钟。

## 验证范围

父节点使用 `provider: docker` 和 `parentRef`。这是 AgentUse 管理的容器组，使用 Pod 的共享网络和卷语义。Server 的 `infractl local` 单容器供应商不参与此路径。

Client 内置 harnessctl 通过只读挂载的 `/opt/harness/bin/codex` 转发 stdio。harness 在组内回环地址上运行真实的 Codex app-server 和本地 Responses API 测试服务。测试服务只回显最新标记，不需要模型密钥，无法验证真实模型推理、外部鉴权或工具执行。转发程序只支持这个测试需要的固定命令，不提供通用的远程 CLI。请勿对外发布测试端口。
