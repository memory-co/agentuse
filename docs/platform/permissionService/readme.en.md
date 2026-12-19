## permissionService · Resource permissions

> The [node](../nodeService/readme.en.md) and [ingress](../ingressService/readme.en.md) proposals separate viewing, harness use, child creation and publication. Enrollment and hosting do not propagate grants. Current rules follow.

Agents, devices, assets, pages and device ports use one `access` list. New resources start with owner access. Share with individual members or the entire namespace. The UI, API and YAML operate on the same grants.

### 1. Roles

| Resource | `viewer` | `user` | `editor` |
| --- | --- | --- | --- |
| Agent | See basic information and version | Invoke and inspect recent runs | Read configuration and publish versions |
| Device | See details and harness status | Same as viewer | Rename the device |
| Asset | See basic information | Read revisions, preview, download, bind or query | Publish revisions |
| Page | View published pages | Read published source | Edit drafts, publish and roll back |
| Device port | Inspect active port details | Open a preview and use the application | Toggle, rename or renew the same target |

Roles include all permissions to their left. The higher of the individual and namespace roles wins. Removing a member deletes their named grants. The resource record determines ownership. Grants cannot assign `owner`. Owners and namespace administrators can manage sharing and deletion. Only the device owner can create, retarget, delete or share ports. Port operations prohibit impersonation.

### 2. YAML

This page is readable by namespace members. Alice can also edit it. Use a member ID for `User.name` and omit `name` for `NamespaceMembers`.

```yaml
apiVersion: agentuse.net/v1
kind: Page
metadata:
  name: weekly
  namespace: default
spec:
  title: Weekly
  publish: true
  source: |
    import { Stat } from "@agentuse/ui"
    export default <Stat value={42}/>
  access:
    - subject: {kind: NamespaceMembers}
      role: viewer
    - subject: {kind: User, name: alice}
      role: editor
```

Omit `access` on update to keep existing grants or send `access: []` to clear them. Access-only changes preserve content versions. Update `spec.access` on existing assets and device ports. Use their application APIs to upload files or configure the local target.

```sh
kubectl -n default get page weekly -o yaml
kubectl -n default patch page weekly --type=merge -p '{"spec":{"access":[]}}'
kubectl -n default get deviceports
kubectl -n default patch deviceport PORT_ID --type=merge -p '{"spec":{"access":[{"subject":{"kind":"User","name":"alice"},"role":"user"}]}}'
```

### 3. Web and API

Open sharing settings in the page header or on the port row in device details. **Devices → Ports shared with me** lists grants even for a private device.

Use `/apis/agentuse.net/v1/namespaces/{namespace}/{resource}/{name}/access` for `agents`, `devices`, `assets`, `pages` and `deviceports`. Address pages by name and ports by record ID. Only sharing managers can read the full list with GET or replace it with PUT. PUT accepts `{"access":[]}` to revoke all grants and returns 204. Missing or null lists, duplicate subjects, unknown roles and users outside the namespace are rejected.

Creation accepts an `access` array. Multipart uploads encode it as a JSON string. Lists expose the caller’s `access_role`, the `namespace_role` for all members, and `shared` for any explicit grant. Agent, device, asset and page filters use `access` with `private` for no grants, `shared` for any grant and `namespace` for namespace-wide use or editing. Collected files match `conversation`.

### 4. Service boundaries and storage

- [Permission service](../../../server/internal/service/permission/service.go) writes [resource_permissions](../../../server/internal/database/models/resource_permissions.go) in the resource transaction. The composite key covers namespace, resource kind and identifier, and subject kind and identifier. Pages use their namespace-unique name.
- [Authorization scopes](../../../server/internal/service/permission/scope.go) apply before filters and pagination. Lists load roles in batches. After commit, both previous and current recipients receive notifications.
- Invoking an agent grants no separate rights to devices or assets. Dispatch checks the agent owner’s access to the specific harness installation. New dependencies must also be usable by the editor. Existing executions retain their pinned versions and ticket lifetimes.
- Collected files inherit conversation access. The system manages the built-in `agentuse` data source. Page data queries use the visitor’s [asset permissions](../assetService/readme.en.md).
- Each [harness installation](../clientService/readme.en.md) has its own `deviceharnesses` permission keyed by its `id`. Only the device owner may switch between no grants and `NamespaceMembers/user` using `spec.harnesses` or the harness scope API. Device inventory access grants no execution rights.
- Port access is independent of device access. Share only with trusted users since applications can accept writes. Revocation invalidates the affected user’s tickets, sessions and streams. Manual forward grants follow the same format and live only in memory. Run-created ports retain the execution ticket and lifetime checks.
- [Initialization](../../../server/internal/database/0001_baseline.go) creates the grant table on a fresh database. An offline import preserves existing grants and filters.
