# 供应商服务

[English](readme.en.md)

一个 Provider 表示一个命名空间内的一份云账号或本地 Docker 授权。比如在 `default` 同时登记 `aws-inventory` 和 `aws-deploy`，前者只发现资源，后者用于创建容器。两份授权可以指向同一账号，也能独立轮换。其他命名空间可以使用相同名称。

## 导入一台已有主机

1. 管理员在「设置 → 空间 → 供应商」点击「新增供应商」。AWS 和阿里云选好平台、填入授权名称和 AK/SK 后即可保存，Server 通过 STS 获取账号。GCP 需指定项目 ID，使用 Server 预配置身份时也要指定目标账号或项目。保存时只验证身份，尚未采集资源。
2. 点击供应商，在右侧点击「刷新资源」。默认盘点授权范围内所有区域的主机和容器，也能指定区域或类型。点击资源可查看云资源 ID、规格、IP、SN 和采集时间。已导入的资源可跳转到节点。
3. 打开「节点 → 新建节点 → 供应商接入 → 导入已有资源」，选供应商，从同一份清单中筛选并勾选资源。Server 只按已保存的 SN 匹配，任一项缺失则拒绝整批导入。新节点归入当前分类，初始状态来自清单，管理方式为 `observed`。已有节点保留原分类和所有者。
4. 云端有变化时，先在设置中刷新清单，再次导入以更新节点状态。其他授权已经导入、已有 Client 节点身份冲突或资源已受管时跳过。清单中的资源消失不会删除节点，移除观察节点只删除本地登记。

## 接入 Server 本机 Docker

1. 在 Server 安装 Python 3 和 Docker CLI，确保运行账号可访问 `/var/run/docker.sock`。Docker 套接字具有很高的主机权限，建议为验证环境使用独立引擎。
2. 在 Server 的 `AGENTUSE_PROVIDER_AMBIENT` 中加入 `default/local/docker` 后重启 Server。把 `default` 替换成目标命名空间，多个授权用逗号分隔。只授权可信空间，其管理员可以盘点整个引擎并启用新容器管理。撤销授权前先清理受管资源，否则 Server 无法回收。
3. 在「设置 → 供应商 → 新增供应商」选择「本地 Docker」，填写授权名称后验证并保存。对应规格为 `{"type":"local","authType":"docker"}`。无需 AK/SK、账号或区域。Server 将引擎 ID 保存为 `account`，区域为 `local`，默认仅发现。引擎变更后需要重新登记。
4. 点击「刷新资源」后从节点页导入。若要验证创建流程，勾选「允许创建和管理新容器」。已有容器始终按观察节点导入。[本地适配器](../infractl/readme.md)只管理自己创建的容器。

## 手动盘点

`providerService` 把清单和时间直接写在该授权的 `v2_providers.inventory` JSON 列中。**清单没有有效期**，Server 重启、查看详情、筛选、导入均使用已保存的数据。只有点击「刷新资源」或显式调用 `discover` 才会请求云端清单。云端已删除的资源在刷新前仍可能被导入。`nodeService` 读取时计算 SN、是否已导入以及节点链接，导入后立即可见。

- 未限制 `spec.regions` 时，全量盘点通过 AWS EC2 或阿里云 ECS 的 `DescribeRegions`、GCP 的 `compute.regions.list` 获取区域。缺少列举区域的权限时可以直接指定区域。显式配置的区域列表限制可用范围。
- 每个区域和资源类型独立记录采集时间。查询成功就替换该范围，空结果会移除旧条目。局部失败沿用上次成功的条目和时间并标记失败。全部失败时保留原清单。单次盘点最多并发执行 4 个资源查询，整份清单上限 32 MiB。
- 更换凭据、授权方式、区域范围或集群后清空旧清单。单独验证身份保留清单。刷新时校验授权版本，避免旧任务覆盖更新后的授权。浏览器、Agent、Client 和工作负载均拿不到已保存的凭据。

## Server 部署

[infractl](../infractl/readme.md) 和受信任的适配器已编入 Server。启动时不预置云账号，不需要指定外部驱动路径。按需在 Server 的 PATH 中安装 Python 3 和对应的 AWS CLI v2、阿里云 CLI 或 gcloud。设置页显示缺失的程序。默认精简容器镜像没有这些工具，构建时可用 `--build-arg SERVER_BASE=<包含所需工具的可信镜像>` 指定运行时基础镜像，确保 UID 65532 有执行权限。

默认从 [Server 持久安全材料](../settingService/readme.md)中的执行密钥用 HKDF-SHA256 派生独立的 32 字节供应商密钥，标签为 `agentuse/provider-credentials/v1`。同一安装重启可继续解密。默认安全材料也在数据库中，生产环境建议使用外部 `AGENTUSE_SECURITY_KEY` 保护它，或单独注入 Base64 编码的 32 字节 `AGENTUSE_PROVIDER_KEY`。显式供应商密钥优先，错误时拒绝操作。所有副本使用相同密钥，单独备份。之前已用显式密钥的部署须继续提供原值。丢失或直接切换密钥后需重新提交凭据。使用 HTTPS 并关闭请求体日志。

| 授权方式 | 适用范围 | `spec.credentials` |
| --- | --- | --- |
| `access_key` | AWS、阿里云 | `accessKey`、`secretKey` |
| `token` | AWS、阿里云临时身份 | 上述两项加 `token`，过期前手工轮换 |
| `assume_role` | AWS IAM、阿里云 RAM | 基础密钥对加 `roleArn`，通过 STS 识别目标账号 |
| `service_account` | Google Cloud | `serviceAccount` 为完整服务账号密钥 JSON 字符串 |
| `docker` | Server 本机 Docker | 省略，需部署者授权目标空间 |
| `ambient` | Server 预配置的 CLI 身份 | 省略 credentials。部署者必须用 `AGENTUSE_PROVIDER_AMBIENT` 明确授权，如 `default/aws/123456789012,dev/gcp/my-project` |

存储凭据经标准输入送到受信任驱动。每次调用使用独立临时 HOME，完成后删除。AWS 使用子进程环境，阿里云和 GCP 在该目录写入临时凭据文件。建议用内存文件系统作为临时目录。`ambient` 单独使用 Server 身份，默认关闭。不要在普通配置、注解或日志中写入密钥。

| 平台 | 主机 | 容器 | 新建受管容器的 `options` |
| --- | --- | --- | --- |
| `local` | 无 | 本机 Docker | 无 |
| `aliyun` | ECS | ECI 容器组 | `vSwitch`、`securityGroup`，可选 `cpu`、`memory` |
| `aws` | EC2 | ECS Task，指定 `cluster` 时限定集群 | `cluster`、`subnet`、`securityGroup`、`executionRole`，可选 `cpu`、`memory` |
| `gcp` | Compute Engine，按可用区标识 | Cloud Run 服务 | `serviceAccount` 为应用身份邮箱，容器只支持一个 TCP 端口 |

默认仅发现。管理员显式设置 `spec.manage=true` 后，才可在**新建**的受管容器规格中指定同名 `providerRef`、匹配的 `provider` 和获准的 `region`，省略 `parentRef`。创建云资源可能计费。此选项不会接管导入的资源。

## API

前缀为 `/apis/agentuse.net/v1/namespaces/{namespace}`。空间成员可读授权摘要。管理、验证、发现和导入均要求空间管理员。Run 票据不能使用这些操作。

| 请求 | 行为 |
| --- | --- |
| `GET /provideradapters`、`GET /provideradapters/{name}` | 只读适配器清单、依赖状态和能力，无账号和凭据 |
| `GET /providers`、`GET /providers/{name}` | 只读元数据、非敏感规格和状态。仅管理员看到 options |
| `POST /providers` | 创建，验证成功后才入库 |
| `PUT /providers/{name}` | 携带上次读取的 `metadata.resourceVersion`。省略 credentials 保留同类型凭据，提供完整新凭据进行轮换。验证失败保留原授权 |
| `POST /providers/{name}/verify` | 重新验证并记录 `Ready` 或 `Failed` 和时间 |
| `DELETE /providers/{name}` | 可传 `preconditions.uid`，被节点引用时返回 409 |
| `GET /providers/{name}/inventory` | 管理员读取已保存的 `items`、`fetchedAt` 和 `scopes`。首次盘点前时间为 0。每项含 `id`、`name`、`sn`、`region`、`type`、`phase` 和 `imported` |
| `POST /providers/{name}/discover` | 提交 `{}` 刷新全部，或指定 `region`、`type`，返回所选范围的清单 |
| `POST /providers/{name}/import` | `ids` 填 1 至 500 个候选 SN，可跨区域和类型，可加 `category`。返回 `added`、`updated`、`skipped` |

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
{"ids":["<sn>"]}
```

## 数据和升级

仅新增 `v2_providers`。`id` 为内部稳定标识，`(namespace,name)` 唯一。`type`、`account` 创建后固定。`auth_type` 标识授权方式。`credentials` 使用 AES-256-GCM，绑定命名空间、ID、平台、账号和授权方式。`spec` 存区域、选项和管理开关，`status` 存最近验证结果。`created_by`、`created_at`、`updated_at` 记录创建者、创建时间和并发版本。节点用 `provider_id` 引用授权。存在引用时只允许轮换凭据或切换授权方式，禁止更改部署参数或删除授权。

供应商变更和验证、节点导入及刷新写入 [操作服务](../operationService/readme.md)。导出 ZIP 排除凭据。旧云配置不会转成有效授权，升级前请先核对旧版受管负载，升级后重新登记并选择性导入。已有受管云容器由管理员在原节点规格中明确补上 `providerRef` 和 `region` 后重新提交，账号、区域和外部身份必须与原记录一致。重新提交可能触发部署，请先核对费用和数据。
