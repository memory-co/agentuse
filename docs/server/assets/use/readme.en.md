## Create assets and bind them to an Agent

Under **Assets → Add asset**, choose **Files**, **Skills**, **Databases**, **Time series** or **Repositories**. For **Files**, use **File source** to upload a file or select an attachment from a conversation. For a skill, upload a ZIP with a root `SKILL.md` containing its name and description.

### Databases and repositories

Name the asset and edit the JSON template. For databases, the username and credential reference are optional.

```json
{"driver":"postgres","host":"db.example.com","port":5432,"database":"app","username":"reader","credential_ref":"db-reader"}
```

For repositories, specify an HTTPS or SSH URL. The Git ref and credential reference are optional.

```json
{"url":"https://git.example.com/team/project.git","ref":"main","credential_ref":"git-reader"}
```

Omit passwords, tokens and credentials in URLs. Repositories store configuration only. Use SQL and time series sources on [pages](../../../platform/pageService/readme.en.md).

### Time series

Each workspace includes a read-only `agentuse` source for PromQL. To add Prometheus, choose a code like `metrics` and edit the descriptor.

```json
{"driver":"prometheus","url":"https://prometheus.example.com","credential_ref":"metrics-reader","timeout":"5s"}
```

Ask the administrator to [authorize](../../../platform/assetService/readme.en.md) the external source, test the connection and preview the query on the asset details screen.

### Pin versions

1. Open **Version history** to preview or download any version. The viewer supports text, ZIP directories, PDFs and images. Owners and workspace administrators can choose **Publish new version** to replace a file, upload a skill with the same name or edit a configuration.
2. In the Agent editor, choose **Linked assets** and select one or more assets. Each defaults to its current version. Choose earlier versions as needed and save. Later asset publications leave these pins intact.
3. On session initialization, the Client places files in `.agentuse-assets` under the working directory, includes their paths in the instructions and loads skills through the harness.

Direct file uploads default to workspace visibility. Other kinds default to private. Collected files follow conversation permissions. Review files and skills before sharing an Agent since its execution environment can read them. Deletion removes assets from selection while preserving existing pins.

## Filter and save a view

The page starts with all assets you can read. Choose **Filter** to combine type, owner and visibility. Conditions within a group must all match. Use **Or** for another group. Choose **Save view** to keep a personal or shared view. Each member sees only the assets they can read.
