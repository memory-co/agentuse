# 供应商服务

[English](readme.en.md)

一个 Provider 表示一个命名空间内的一份云账号授权。比如在 `default` 同时登记 `aws-inventory` 和 `aws-deploy`，前者只发现资源，后者用于创建容器。两份授权可以指向同一账号，也能独立轮换。其他命名空间可以使用相同名称。

## 导入一台已有主机

1. 管理员在「设置 → 空间 → 供应商」添加授权，填写目标账号、区域和凭据，点击「验证并保存」。AWS 和阿里云用 STS 核对目标账号，GCP 用 `projects describe` 核对项目 ID。验证只确认身份，列举和创建权限由云端在执行时校验。
2. 打开「节点 → 从云端导入」，选择授权、区域和主机或容器。点击「发现资源」只读云清单，不写节点。
3. 勾选资源，确认导入。Server 使用同一授权重新查清单，按 SN 匹配所选项。任一项消失则整批拒绝。新节点归入当前分类，状态来自云端，管理方式为 `observed`。已有节点保留原分类和所有者。
4. 同一授权再次导入会刷新匹配节点的状态。其他授权已经导入、已有 Client 节点身份冲突或资源已受管时跳过。不会定时扫描，也不会因某次清单缺失而删除节点。移除观察节点只删除本地登记。

`nodeService` 负责资源归属、SN、节点生命周期和选择性导入。`providerService` 负责授权解析、身份验证、凭据保护和驱动调用。新服务可在当前命名空间内解析授权并提交由服务端构造的命令。浏览器、Agent、Client 和工作负载均拿不到已保存的凭据。

## Server 部署

安装 Python 3 及所用云的 `aws` CLI v2、`aliyun` CLI 或 `gcloud`。将仓库的 [provider.py](../../../deploy/node/provider.py) 安装到 Server 可执行且仅部署者可修改的路径，确保 CLI 在 Server 的 PATH 中。

```sh
export AGENTUSE_NODE_CLOUD_DRIVER=/opt/agentuse/provider.py
# 首次生成一次，放进部署环境的密钥管理系统
openssl rand -base64 32
```

把生成值作为 `AGENTUSE_PROVIDER_KEY` 注入 Server。所有副本使用同一个密钥，单独备份，重启时不要重新生成。丢失密钥后须重新提交凭据。通过 HTTPS 登记，关闭代理对请求体的记录。

| 授权方式 | 适用范围 | `spec.credentials` |
| --- | --- | --- |
| `access_key` | AWS、阿里云 | `accessKey`、`secretKey` |
| `token` | AWS、阿里云临时身份 | 上述两项加 `token`，过期前手工轮换 |
| `assume_role` | AWS IAM、阿里云 RAM | 基础密钥对加 `roleArn`，账号填写目标账号 |
| `service_account` | Google Cloud | `serviceAccount` 为完整服务账号密钥 JSON 字符串 |
| `ambient` | Server 预配置的 CLI 身份 | 省略 credentials。部署者必须用 `AGENTUSE_PROVIDER_AMBIENT` 明确授权，如 `default/aws/123456789012,dev/gcp/my-project` |

存储凭据经标准输入送到受信任驱动。每次调用使用独立临时 HOME，完成后删除。AWS 使用子进程环境，阿里云和 GCP 在该目录写入临时凭据文件。建议用内存文件系统作为临时目录。`ambient` 单独使用 Server 身份，默认关闭。不要在普通配置、注解或日志中写入密钥。

| 平台 | 主机 | 容器 | 新建受管容器的 `options` |
| --- | --- | --- | --- |
| `aliyun` | ECS | ECI 容器组 | `vSwitch`、`securityGroup`，可选 `cpu`、`memory` |
| `aws` | EC2 | ECS Task，指定 `cluster` 时限定集群 | `cluster`、`subnet`、`securityGroup`、`executionRole`，可选 `cpu`、`memory` |
| `gcp` | Compute Engine，按可用区标识 | Cloud Run 服务 | `serviceAccount` 为应用身份邮箱，容器只支持一个 TCP 端口 |

默认仅发现。管理员显式设置 `spec.manage=true` 后，才可在**新建**的受管容器规格中指定同名 `providerRef`、匹配的 `provider` 和获准的 `region`，省略 `parentRef`。创建云资源可能计费。此选项不会接管导入的资源。

## API

前缀为 `/apis/agentuse.net/v1/namespaces/{namespace}`。空间成员可读授权摘要。管理、验证、发现和导入均要求空间管理员。Run 票据不能使用这些操作。

| 请求 | 行为 |
| --- | --- |
| `GET /providers`、`GET /providers/{name}` | 只读元数据、非敏感规格和状态。仅管理员看到 options |
| `POST /providers` | 创建，验证成功后才入库 |
| `PUT /providers/{name}` | 携带上次读取的 `metadata.resourceVersion`。省略 credentials 保留同类型凭据，提供完整新凭据进行轮换。验证失败保留原授权 |
| `POST /providers/{name}/verify` | 重新验证并记录 `Ready` 或 `Failed` 和时间 |
| `DELETE /providers/{name}` | 可传 `preconditions.uid`，被节点引用时返回 409 |
| `POST /providers/{name}/discover` | 提交区域和类型，返回 `items`，每项含 `id`、`name`、`sn`、`scope`、`phase`、`imported` |
| `POST /providers/{name}/import` | 在发现条件上追加 `ids`，填 1 至 500 个候选 SN，可加 `category`。返回 `added`、`updated`、`skipped` |

以下示例使用已获部署者授权的 Server 身份。支持 `kubectl get providers -n default`。授权写入使用 POST 和 PUT，不支持 apply，避免凭据进入 last-applied 注解。

```json
{
  "apiVersion": "agentuse.net/v1",
  "kind": "Provider",
  "metadata": {"name": "aws-inventory", "namespace": "default"},
  "spec": {"type": "aws", "account": "123456789012", "regions": ["us-east-1"], "authType": "ambient"}
}
```

先向 `/providers/aws-inventory/discover` 提交 `{"region":"us-east-1","type":"machine"}`。再向 `/providers/aws-inventory/import` 提交以下请求，将占位值替换成返回的 `items[].sn`。

```json
{"region":"us-east-1","type":"machine","ids":["<sn>"]}
```

## 数据和升级

仅新增 `v2_providers`。`id` 为内部稳定标识，`(namespace,name)` 唯一。`type`、`account` 创建后固定。`auth_type` 标识授权方式。`credentials` 使用 AES-256-GCM，绑定命名空间、ID、平台、账号和授权方式。`spec` 存区域、选项和管理开关，`status` 存最近验证结果。`created_by`、`created_at`、`updated_at` 记录创建者、创建时间和并发版本。节点用 `provider_id` 引用授权。存在引用时只允许轮换凭据或切换授权方式，禁止更改部署参数或删除授权。

供应商变更和验证、节点导入及刷新写入 [操作服务](../operationService/readme.md)。导出 ZIP 排除凭据。旧云配置不会转成有效授权，升级前请先核对旧版受管负载，升级后重新登记并选择性导入。已有受管云容器由管理员在原节点规格中明确补上 `providerRef` 和 `region` 后重新提交，账号、区域和外部身份必须与原记录一致。重新提交可能触发部署，请先核对费用和数据。
