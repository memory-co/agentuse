# 容器与 Kubernetes 部署

AgentUse Server 镜像支持 Linux amd64 和 arm64，包含管理网页以及 Linux 和 macOS 的 amd64、arm64 Client。设备注册命令仍从 Server 获取 `setup.sh` 和对应的 Client 安装包。

每个 GitHub Release 包含同版本的 GHCR 镜像、镜像归档和 Helm chart，文件校验值见 Release 的 `SHA256SUMS`。开发镜像使用 `:main`。

> **升级到 v0.4.1**。从 v0.4.0 升级时，先备份数据库和文件存储，停止旧版 Server 后再启动新版，启动时自动迁移。v0.3.x 及更早版本仍需使用空数据库和新的文件存储位置独立部署。[部署与备份说明](database.md#结构版本)

## Docker 启动

下面的示例从公开 Release 导入 amd64 镜像。arm64 环境使用 `agentuse-server-image-linux-arm64.tar.gz`。

```bash
curl -fLO https://github.com/memory-co/agentuse/releases/download/v0.4.1/agentuse-server-image-linux-amd64.tar.gz
docker load -i agentuse-server-image-linux-amd64.tar.gz
docker run -d --name agentuse -p 8080:8080 -v agentuse-data:/data \
  ghcr.io/memory-co/agentuse-server:v0.4.1
docker logs agentuse
```

有 GHCR 拉取权限时，也可以直接运行同一条 `docker run` 命令。首次登录使用日志中的管理员设置链接。需要远程设备接入时，通过 `AGENTUSE_PUBLIC_URL` 设置设备可以访问的地址。

## 安装

需要 Kubernetes 1.23+ 及可用的默认 StorageClass，或自行提供可绑定的卷。

### 原生 YAML

克隆仓库后，可在 `deploy/kubernetes.yaml` 中预设 `AGENTUSE_ADMIN_EMAIL`，或通过一次性设置链接填写邮箱。可按需调整镜像标签、PVC 大小或 `storageClassName`。如需接入远程设备，将 `AGENTUSE_PUBLIC_URL` 设置为设备可访问的地址。

```bash
kubectl create namespace agentuse
kubectl apply -n agentuse -f deploy/kubernetes.yaml
```

### Helm

```bash
helm upgrade --install agentuse \
  https://github.com/memory-co/agentuse/releases/download/v0.4.1/agentuse-0.4.1.tgz \
  --namespace agentuse --create-namespace
```

常用参数见 [values.yaml](../../deploy/helm/agentuse/values.yaml)。下面的示例开启 Ingress，并使用命名空间内已有的 TLS Secret。

```yaml
ingress:
  enabled: true
  className: nginx
  host: agentuse.example.com
  tlsSecretName: agentuse-tls
persistence:
  size: 20Gi
```

将示例保存为 `values.agentuse.yaml`，安装或更新时加上 `-f values.agentuse.yaml`。如果 TLS 在 Ingress 之前终止，或通过 LoadBalancer、其他反向代理对外提供服务，可显式设置 `publicURL`。反向代理应转发根路径下的 HTTP 请求和 WebSocket Upgrade，允许设备和浏览器维持长连接。

### 登录

```bash
kubectl -n agentuse rollout status deploy/agentuse
kubectl -n agentuse logs deploy/agentuse
kubectl -n agentuse port-forward svc/agentuse 8080:8080
```

首次启动日志包含管理员设置密码链接。默认公开地址为 `http://localhost:8080`，适合本机转发测试。实际接入设备时使用配置的公开地址登录，再复制设备注册命令。

## 镜像拉取权限

GHCR 初次发布时默认将镜像包设为私有。包管理员可以在 GitHub 的 Package settings 中将可见性设为 Public，允许集群匿名拉取。[GitHub Packages 可见性说明](https://docs.github.com/en/packages/learn-github-packages/configuring-a-packages-access-control-and-visibility)

对私有镜像，先在部署命名空间创建镜像拉取 Secret。GHCR 凭据需有 `read:packages` 和对应包的读取权限。将 Secret 名称填入 Helm 的 `imagePullSecrets`，例如 `--set 'imagePullSecrets[0].name=ghcr'`。使用原生 YAML 时填在 Deployment 的 `spec.template.spec.imagePullSecrets`。

使用公开 Release 的镜像归档时，可预载到每个执行 Server Pod 的节点并保留默认的 `IfNotPresent`。也可导入镜像后推送到集群可拉取的仓库，再通过 `image.repository` 和 `image.tag` 选用它。

## 存储与更新

- 部署使用单副本和 `Recreate`，更新期间旧 Pod 先退出，随后新 Pod 接管。默认 PVC 保存 `/data/.agentuse` 下的 SQLite 数据库和本地文件。设备信任根和签名密钥随数据库保存。
- Helm 支持通过 `persistence.existingClaim` 使用已有 PVC。Chart 创建的 PVC 在 Helm 卸载时保留，重装可引用该 PVC。使用原生 YAML 时，如需保留数据，只删除 Deployment 和 Service。
- 可通过 `envFrom` 配置数据库 DSN 和 OSS 或 S3 文件后端。MySQL/PostgreSQL 还需要从 Secret 注入 `AGENTUSE_SECURITY_KEY`，可通过 `envFrom` 或 `security.existingSecret` 引用。数据库和文件都外置后，可以设置 `persistence.enabled=false`，并用 `database.driver` 选 `mysql` 或 `postgres`，`files.backend` 选 `oss` 或 `s3`。Chart 会挂载 `emptyDir` 作为临时工作目录。 [数据库配置](database.md) · [S3 存储](cli.md#s3-存储)
- 切换到 `0001_resource_inbox` 的部署请指向空数据库和新的文件存储位置，保留原备份。详见[数据库配置与升级](database.md#结构版本)。
- 使用原生 YAML 时，修改镜像标签后重新 `kubectl apply`。使用 Helm 时，带上现有 values 文件，换成新版 chart 的下载地址后执行 `helm upgrade`。如使用 `:main` 开发镜像，设置 `image.pullPolicy=Always` 后可重新启动 Deployment 拉取更新。

## 自行构建

```bash
docker build --build-arg VERSION="$(git describe --tags --always)" -t agentuse-server:local .
```

使用自建仓库时，推送镜像后在原生 YAML 中替换 `image`，或设置 Helm 的 `image.repository` 和 `image.tag`。[镜像构建工作流](../../.github/workflows/container.yml)
