## Connect a device

1. Open **Devices** from the sidebar, click **Add device**, and copy its registration command.
2. Run the command on the computer that will execute tasks. The Client connects to the current workspace and reports the harnesses it found.
3. Check that the device reports the harness you want, then open **Agents** and create an Agent using that device and harness. The Agent is then available in Explore.

### Start an exploration from your app

Create a conversation using the workspace-scoped API, then send a message. Authenticate with an account token that can access the workspace. Replace the workspace, conversation, and Agent IDs with your own values.

Send `Accept: application/vnd.agentuse.dto+json` with both requests. Use the workspace ID for `{namespace}`.

- `POST /apis/agentuse.net/v1/namespaces/{namespace}/conversations` with a body such as `{"mode":"single"}`.
- `POST /apis/agentuse.net/v1/namespaces/{namespace}/conversations/{id}/messages` with a body like this.

```json
{
  "prompt": "List the open questions in this material",
  "to_agent_ids": ["reviewer"]
}
```

[Read the API documentation](../../api.md)
