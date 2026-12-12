## permissionService · Resource permissions

Agents, devices and uploaded assets share one access list per resource. The owner or a namespace administrator can grant access to individual members or to the entire namespace. The web app, API and YAML all use this list.

### 1. Roles

| Role | Agent | Device | Asset |
| --- | --- | --- | --- |
| `viewer` | Read basic information | See device information and harness status | Read metadata |
| `user` | Invoke the Agent and see recent runs | Select enabled harnesses for your Agents | Read versions, preview, download, bind or query |
| `editor` | Inspect configuration and history, publish versions | Rename and toggle harnesses | Publish versions |

Each role includes the capabilities above it. The highest matching grant wins. Removing a personal grant leaves any namespace access in effect. Leaving a namespace removes that member’s personal grants.

The resource identifies its owner. The `owner` role cannot be granted. Only the owner and namespace administrators can manage grants and delete resources. Reset, upgrade and port operations retain their own checks. Administrative access alone does not let an administrator use someone else’s private device or Agent for their own tasks.

### 2. YAML

Add these fields to the Agent manifest in the [control plane guide](../cloudNativeControlPlane/readme.en.md). `User.name` is a member’s stable user ID. `NamespaceMembers` always refers to the current namespace and has no name.

```yaml
spec:
  access:
    - subject:
        kind: NamespaceMembers
      role: user
    - subject:
        kind: User
        name: alice
      role: editor
```

Everyone can invoke the Agent. Alice can also publish new versions. Remove the first entry to share only with Alice. Omitting `access` preserves existing grants. An explicit `access: []` revokes all grants. Changing only access keeps the current Agent or asset version.

Upload asset content through the file API. To revoke sharing on an existing resource, substitute its name in this merge patch.

```sh
kubectl -n default get agent assistant -o yaml
kubectl -n default patch agent assistant --type=merge -p '{"spec":{"access":[]}}'
```

### 3. Web and API

Open sharing settings, select a namespace role or add a member, then save. Creation forms submit grants with the resource. Agents and devices default to private. Direct file uploads default to namespace use. Other upload kinds default to private.

Use `/apis/agentuse.net/v1/namespaces/{namespace}/{resource}/{name}` as the prefix. Choose `agents`, `devices` or `assets` for the resource.

| Endpoint | Behavior |
| --- | --- |
| `GET …/access` | Returns `{"access":[...]}` to the owner and namespace administrators |
| `PUT …/access` | Replaces the entire list and returns 204. An empty array revokes grants. Missing or null lists, duplicate subjects, nonmembers and invalid roles fail validation |

Agent and device creation accept an `access` array in the application API. Uploads use a multipart field named `access` containing the JSON array as a string. The typed list returns the caller’s `access_role` and a `shared` flag. Filter by `private` for no grants, `shared` for any grant and `workspace` for namespace use or edit access. Use `conversation` for collected attachments.

### 4. Service boundaries and upgrades

- The [permission service](../../../server/internal/service/permission/service.go) owns [resource_permissions](../../../server/internal/database/models/resource_permissions.go). The unique key combines namespace, resource type, resource ID, subject type and subject ID. Domain services manage resource lifecycles. Their changes and grant writes commit together.
- [Scope, Allowed, GetRole and Can](../../../server/internal/service/permission/scope.go) constrain list queries and operations. Namespace and access checks precede filtering and pagination. Lists load grants in batches. Previous and new recipients receive invalidations after commit.
- Using an Agent grants no direct access to its devices or assets. Dispatch checks device access for the Agent owner. Editors must also be able to use any new dependencies they attach. Submitted work and execution credentials retain their version pins and time limits.
- Collected files inherit source conversation access. The built-in `agentuse` source is system-managed. External data sources still require [asset service](../assetService/readme.en.md) connection and query checks. Pages, ports, conversations and execution credentials retain separate authorization.
- [Migration 0029](../../../server/internal/database/migrate_permissions.go) converts workspace visibility to a `NamespaceMembers` grant with role `user`. Private resources get no grants. Authorization ignores the legacy `visibility` column. Compatibility APIs project visibility from the grants. Legacy toggles preserve individual grants.
