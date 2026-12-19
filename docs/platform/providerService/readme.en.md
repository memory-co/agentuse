# Provider service

[简体中文](readme.md)

A Provider grants one namespace access to a cloud account or project. For example, `aws-inventory` and `aws-deploy` can address the same AWS account with different permissions and independently rotated credentials.

## Import an existing instance

1. In Settings → Workspace → Providers, add the account, regions and authorization. Save checks the target account using STS for AWS and Alibaba Cloud or `projects describe` for Google Cloud. Inventory and provisioning permissions are checked when used.
2. In Nodes → Import from cloud, select the provider, region and machine or container. Discover requests a read-only inventory. Discovery creates no nodes.
3. Select resources and import. Server fetches inventory again, rejects missing selections and records observed nodes in the current category. Reimport refreshes the phase without changing ownership or category. Other authorizations, conflicting identities and managed workloads are skipped. There is no background scan or automatic removal of missing resources.
4. Removing an observed node leaves the cloud resource intact. Only newly created managed containers can use a deployment grant.

`nodeService` owns inventory mapping, serials, lifecycle and import. `providerService` resolves grants, verifies identity and passes credentials to trusted drivers. Other services build commands server-side. Stored credentials never go to the browser, agents, Clients or workloads.

## Deployment

Install Python 3, the executable [driver](../../../deploy/node/provider.py) and the applicable AWS CLI v2, Alibaba Cloud CLI or gcloud in Server's PATH. Restrict driver writes to the operator. Set `AGENTUSE_NODE_CLOUD_DRIVER` to its absolute path. Generate a key once with `openssl rand -base64 32` and inject the result as `AGENTUSE_PROVIDER_KEY` on every Server replica. Back it up separately. Losing the key requires entering credentials again. Use HTTPS and disable request body logging.

| authType | Cloud | Write-only credentials |
| --- | --- | --- |
| `access_key` | AWS, Alibaba | `accessKey`, `secretKey` |
| `token` | AWS, Alibaba | Key pair and `token`. Rotate manually before expiry |
| `assume_role` | AWS IAM, Alibaba RAM | Key pair and `roleArn` for the target account |
| `service_account` | GCP | `serviceAccount` containing the service account key as a JSON string |
| `ambient` | Server CLI identity | Omit credentials. Requires operator opt-in via `AGENTUSE_PROVIDER_AMBIENT` such as `default/aws/123456789012,dev/gcp/my-project` |

The driver receives secrets over stdin. Stored authorizations use a per-call temporary HOME, removed after use. AWS uses environment variables. Alibaba and GCP use private temporary files. Prefer a memory-backed temporary directory. Ambient grants explicitly use the host identity.

| Type | Machines | Containers | Required management options |
| --- | --- | --- | --- |
| `aws` | EC2 | ECS tasks, optionally scoped to `cluster` | `cluster`, `subnet`, `securityGroup`, `executionRole` |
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
| `GET /providers` and `GET /providers/{name}` | Public projection with no credentials |
| `POST /providers` | Verify and create |
| `PUT /providers/{name}` | Require `metadata.resourceVersion`. Omit credentials to keep the same authorization or submit a replacement. Verification failure retains the current grant |
| `POST /providers/{name}/verify` | Record Ready or Failed and verification time |
| `DELETE /providers/{name}` | Optional `preconditions.uid`. Referenced grants return 409 |
| `POST /providers/{name}/discover` | Submit `{"type":"machine","region":"us-east-1"}`. Items include id, name, sn, scope, phase and imported |
| `POST /providers/{name}/import` | Add `"ids":["<sn>"]` with 1–500 serials and optional category. Returns added, updated and skipped counts |

`v2_providers` stores a stable ID, unique `(namespace,name)`, immutable type and account, auth_type, encrypted credentials, spec, verification status, creator and timestamps. AES-256-GCM binds each secret to the namespace, ID, cloud, account and auth type. Nodes reference `provider_id`. While referenced, placement changes and deletion are blocked. Credentials can still rotate. [Operations](../operationService/readme.en.md) record changes, verification, imports and refreshes. Export ZIPs omit credentials. Review legacy managed workloads before upgrading. Register authorizations explicitly and reimport existing inventory. For legacy managed cloud containers, an administrator can explicitly resubmit the original node spec with `providerRef` and `region` for the same pinned cloud target. Review potential redeployment costs and data loss first.
