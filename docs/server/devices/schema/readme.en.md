## Nodes and Clients

A node represents a compute environment. Register a Client in node details, or choose **Add client** in **Nodes** for a new machine. A single process can connect to several servers or namespaces through separate profiles.

A **device** is a Client registration in a single workspace. One Client can connect to multiple workspaces from the same computer, with a separate registration and credentials for each. The Client reports local harnesses. They default to **Only me**. A device owner can select **Everyone in this namespace** for a specific harness so members can run their agents on that computer. Device information and ports have separate permissions. Browse the adapters and setup guides in **Settings → Harnesses**.

Device status shows whether the Client is connected. Running work also depends on whether the selected harness is detected, the agent owner’s permission to use it, and the Client’s current execution capacity. [Device design](../../../platform/clientService/readme.en.md)

Device details show the serial number (SN) reported at Client startup. Missing permissions, virtual hardware and vendor placeholders may yield a dash. Registration and execution continue normally.

## Check device load

The list shows CPU, memory and disk usage for online devices. Open a device to see used and total capacity, sample time and load averages over 1, 5 and 15 minutes. CPU usage is measured in logical cores. Disk usage covers the filesystem holding the session directory. The Client samples every 10 seconds. Offline devices show the last sample. A dash indicates a missing measurement.

## Preview a local service

In device details, add a port under **Ports**. Enter the HTTP port on `127.0.0.1` and choose a role for a member or the entire namespace. Recipients can use **Ports shared with me** to find the port. Select **Open preview** when connected. Disabling the port closes the preview and leaves the service running. Previews open at `/proxy/<preview-id>/` on the main site by default. For apps that require their own site root, an administrator can [configure a separate preview domain](../../../platform/agentuse-proxy/readme.en.md).

A preview expires after **60 minutes** by default. Edit the lifetime in minutes or explicitly select **Keep open indefinitely**. Only the device owner can view the last 100 events under **Activity**. Entries distinguish user actions, AI runs and automatic expiry. Conversation links show where an AI preview started and whether a parent coordinator closed it. Editing an AI preview in the device page hands control to the owner.
