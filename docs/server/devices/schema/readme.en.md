## One Client can connect to multiple workspaces

A **device** is a Client registration in a single workspace. One Client can connect to multiple workspaces from the same computer, with a separate registration and credentials for each. The Client detects and reports local harnesses, which you can enable in the device's details. Browse the adapters and setup guides in **Settings → Harnesses**.

Device status shows whether the Client is connected. Running work also depends on whether the selected harness is available and enabled, and on the Client’s current execution capacity. [Device design](../../../platform/deviceService/readme.en.md)

Device details show the serial number (SN) reported at Client startup. Missing permissions, virtual hardware and vendor placeholders may yield a dash. Registration and execution continue normally.

## Preview a local service

In device details, add a port under **Ports**. Enter the HTTP port on `127.0.0.1` and keep it private unless the service is safe to share with the whole workspace. Select **Open preview** when connected. Disabling the port closes the preview and leaves the service running. The server needs a [separate HTTPS preview domain](../../../platform/agentuse-proxy/readme.en.md).
