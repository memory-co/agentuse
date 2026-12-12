// Compile a consumer using only the SDK's public entrypoint.
import { Client, type Device, type InboxEntry, type IssuePage, type View } from "../nodejs/index.js";

async function useSDK(client: Client, id: string, attachment_id: string) {
  const api = client.api();
  const inbox: InboxEntry[] = await api.listInbox();
  const views: View[] = await api.listViews({ kind: "issue" });
  const issues: IssuePage = await api.listIssues({ match_any_person: false });
  const device: Device = await client.createDevice(null, "test");
  const pin: string | undefined = device.setup_server_pin;
  const pdf: Response = await api.previewAttachmentPdf({ id, attachment_id, range: "bytes=0-3" });
  // @ts-expect-error A PDF request must have a byte range.
  await api.previewAttachmentPdf({ id, attachment_id });
  // @ts-expect-error message_seq is a number in ReadInboxRequest.
  await api.markInboxRead({ id, body: { message_seq: "1" } });
  return { inbox, views, issues, pin, metrics: device.metrics, pdf };
}
