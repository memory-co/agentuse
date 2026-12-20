# Provider service

[简体中文](readme.md)

A Provider grants one namespace access to a cloud account, project or local Docker engine. For example, `aws-inventory` and `aws-deploy` can address the same AWS account with different permissions and independently rotated credentials.

## Import an existing instance

1. Open Settings → Workspace → Providers. For AWS and Alibaba Cloud, select the platform and enter a grant name and key pair. STS identifies the account. GCP requires a project ID. Ambient grants require an explicit account or project. Saving checks identity only.
2. Select the grant and click Refresh resources. The default covers machines and containers in all allowed regions. To narrow the refresh, specify a region or type. Expand a resource for its ID, IPs, serial, collection time and a link to its node when available.
3. In Nodes → New node → Use a provider → Import existing, choose the provider and select entries from the saved inventory. Missing serials reject the batch. The Server creates observed nodes in the current category. To update their phase, refresh in Settings and import again. Ownership and category stay intact. Conflicting identities and managed workloads are skipped.
4. Removing an observed node leaves the cloud resource intact. Only newly created managed containers can use a deployment grant.

## Connect Server’s local Docker engine

1. Install Python 3 and Docker CLI on Server and allow its process to access `/var/run/docker.sock`. Docker socket access is highly privileged. Prefer a dedicated test engine.
2. Include `default/local/docker` in the comma-separated Server variable `AGENTUSE_PROVIDER_AMBIENT` and restart Server. Replace `default` with the intended namespace. Grant only trusted namespaces access. Their administrators can list the entire engine and enable provisioning. Clean up managed workloads before revoking access.
3. Under Settings → Providers → Add provider, choose Local Docker and enter a name. The spec is `{"type":"local","authType":"docker"}`. Server discovers the engine ID as the immutable account and uses region `local`. No keys are needed. Register a new grant if the engine changes.
4. Refresh resources, then import from Nodes. Enable managed containers separately to test provisioning. The [local adapter](../infractl/readme.en.md) only controls containers it created. Imports remain read-only.

## Manual inventory

`providerService` stores each grant’s snapshot directly in `v2_providers.inventory`. **Snapshots never expire.** Only Refresh resources or an explicit `discover` request lists cloud resources. Viewing, filtering, restarting the Server and importing reuse the stored snapshot. A deleted cloud resource may still be imported until the next refresh. `nodeService` derives serials, import status and links when reading the snapshot.

- With no `spec.regions` restriction, full scans require AWS EC2 or Alibaba ECS `DescribeRegions`, or GCP `compute.regions.list`. Specify a single region to skip region enumeration. Explicit region lists restrict placement and discovery.
- Each region and resource type has a collection time. Successful results replace the previous scope, including empty lists. Failed scopes keep their last data and timestamp with a failure flag. A total failure leaves the snapshot intact. At most four list calls run concurrently per Server. Snapshots are limited to 32 MiB.
- Credential rotation and changes to the authorization method, allowed regions or cluster clear the snapshot. Verification preserves it. Concurrent writes check the grant version. Saved credentials never go to browsers, agents, Clients or workloads.

## Deployment

Server embeds [infractl](../infractl/readme.en.md) and its trusted adapters. No accounts are seeded and no driver path is required. Install Python 3 and the relevant AWS CLI v2, Alibaba Cloud CLI or gcloud in the Server PATH. Settings lists missing tools. The default scratch image lacks these programs. Use `--build-arg SERVER_BASE=<trusted-image-with-tools>` and grant UID 65532 execution access.

The default key derives from the installation’s persisted execution key using HKDF-SHA256 with label `agentuse/provider-credentials/v1`. The database also holds [Server security material](../settingService/readme.en.md). Protect it with an external `AGENTUSE_SECURITY_KEY` or supply a separate 32-byte base64-encoded `AGENTUSE_PROVIDER_KEY`. An explicit provider key takes precedence and must be valid. Keep the same value across replicas and restarts, including existing installations using a custom key. Back up external keys separately. Losing or replacing the key requires resubmitting credentials. Use HTTPS and disable request body logging.

| authType | Cloud | Write-only credentials |
| --- | --- | --- |
| `access_key` | AWS, Alibaba | `accessKey`, `secretKey` |
| `token` | AWS, Alibaba | Key pair and `token`. Rotate manually before expiry |
| `assume_role` | AWS IAM, Alibaba RAM | Key pair and `roleArn` for the target account |
| `service_account` | GCP | `serviceAccount` containing the service account key as a JSON string |
| `docker` | Server Docker engine | Omit credentials. Requires an operator grant |
| `ambient` | Server CLI identity | Omit credentials. Requires operator opt-in via `AGENTUSE_PROVIDER_AMBIENT` such as `default/aws/123456789012,dev/gcp/my-project` |

The driver receives secrets over stdin. Stored authorizations use a per-call temporary HOME, removed after use. AWS uses environment variables. Alibaba and GCP use private temporary files. Prefer a memory-backed temporary directory. Ambient grants explicitly use the host identity.

| Type | Machines | Containers | Required management options |
| --- | --- | --- | --- |
| `aws` | EC2 | ECS tasks, optionally scoped to `cluster` | `cluster`, `subnet`, `securityGroup`, `executionRole` |
| `local` | None | Server Docker | None |
| `aliyun` | ECS | ECI groups | `vSwitch`, `securityGroup` |
| `gcp` | Compute Engine by zone | Cloud Run services | `serviceAccount` runtime email, one TCP port |

AWS and Alibaba accept optional `cpu` and `memory`. Deployment can incur charges. To allow it, set `spec.manage=true` and use `providerRef`, matching `provider` and an authorized `region` on a new managed container without `parentRef`.

## API and storage

Prefix all requests with `/apis/agentuse.net/v1/namespaces/{namespace}`. Members can read summaries. Administrators can view options and perform writes and discovery. Run tickets cannot invoke these operations. Use `kubectl get providers -n default` for inventory. Write with POST and PUT to avoid storing secrets in last-applied annotations.

```json
{
  "apiVersion": "agentuse.net/v1",
  "kind": "Provider",
  "metadata": {"name":"aws-inventory","namespace":"default"},
  "spec": {"type":"aws","account":"123456789012","regions":["us-east-1"],"authType":"ambient"}
}
```

| Endpoint | Behavior |
| --- | --- |
| `GET /provideradapters` and `GET /provideradapters/{name}` | Read-only adapter capabilities and dependencies, with no accounts or credentials |
| `GET /providers` and `GET /providers/{name}` | Public projection with no credentials |
| `POST /providers` | Verify and create |
| `PUT /providers/{name}` | Require `metadata.resourceVersion`. Omit credentials to keep the same authorization or submit a replacement. Verification failure retains the current grant |
| `POST /providers/{name}/verify` | Record Ready or Failed and verification time |
| `DELETE /providers/{name}` | Optional `preconditions.uid`. Referenced grants return 409 |
| `GET /providers/{name}/inventory` | Administrators read saved items, fetchedAt and scopes. Before the first refresh, fetchedAt is zero |
| `POST /providers/{name}/discover` | Refresh all with `{}` or limit by region and type. Returns the selected scopes and items |
| `POST /providers/{name}/import` | Supply `{"ids":["<sn>"]}` with 1–500 saved serials across regions and types, plus an optional category. Returns added, updated and skipped counts |

`v2_providers` stores a stable ID, unique `(namespace,name)`, immutable type and account, auth_type, encrypted credentials, spec, verification status, creator and timestamps. AES-256-GCM binds each secret to the namespace, ID, cloud, account and auth type. Nodes reference `provider_id`. While referenced, placement changes and deletion are blocked. Credentials can still rotate. [Operations](../operationService/readme.en.md) record changes, verification, imports and refreshes. Export ZIPs omit credentials. Review legacy managed workloads before upgrading. Register authorizations explicitly and reimport existing inventory. For legacy managed cloud containers, an administrator can explicitly resubmit the original node spec with `providerRef` and `region` for the same pinned cloud target. Review potential redeployment costs and data loss first.
