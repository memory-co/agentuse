import assert from "node:assert/strict";
import { AgentuseError, Client } from "../nodejs/index.js";

const client = new Client({
  baseUrl: process.env.SDK_TEST_URL,
  token: process.env.SDK_TEST_TOKEN,
  namespace: process.env.SDK_TEST_NAMESPACE,
});
const api = client.api();
const user = await client.me(null);
assert.equal((await client.api(user.id).listConversations()).length, 1);
await assert.rejects(client.api("missing-sdk-user").listConversations(), AgentuseError);
const device = (await api.listDevices()).find((d) => d.name === "python");
assert.ok(device);
assert.deepEqual(await client.getResourceAccess(null, "devices", device.id), []);
assert.deepEqual((await api.listDevicePorts({ id: device.id })).ports, []);

const {
  conversation: { id },
  message,
} = await client.createConversation(null, { title: "Node SDK", prompt: "test" });
assert.equal((await client.waitConversation(null, id, { timeout: 2000 })).messages[0].content, "test");
assert.ok((await api.listInbox()).some((entry) => entry.conversation.id === id));
await api.markInboxRead({ id, body: { message_seq: message.seq } });
const view = (await api.listViews({ kind: "issue" }))[0];
assert.deepEqual(view.config.filters, [[{ field: "status", value: "open" }]]);
assert.equal((await api.listIssues({ filters: JSON.stringify(view.config.filters) })).items[0].title, "Test SDK");

const note = await client.uploadAttachment(null, id, "note.txt", new Blob(["abcdef"]));
const input = { id, attachment_id: note.id };
assert.equal((await api.previewAttachment(input)).kind, "text");
assert.equal((await api.previewAttachmentText({ ...input, offset: 1, limit: 4 })).text, "bcde");
assert.equal(await (await client.downloadAttachment(null, id, note.id)).text(), "abcdef");
const file = { filename: "doc.pdf", stream: Buffer.from("%PDF-1.7\n%%EOF") };
const pdf = await api.uploadAttachment({ id, file });
const range = await api.previewAttachmentPdf({ id, attachment_id: pdf.id, range: "bytes=0-3" });
assert.equal(range.status, 206);
assert.equal(await range.text(), "%PDF");
const zip = (await api.listAssets()).find((a) => a.filename === "test.zip");
assert.equal(
  (await api.previewAssetZip({ id: zip.id, version: String(zip.current_version) })).entries[0].name,
  "hello.txt",
);
console.log("Node.js SDK passed");
