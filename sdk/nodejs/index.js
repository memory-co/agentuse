import { randomBytes } from "node:crypto";
import { API } from "./generated.js";
export { API, VERSION } from "./generated.js";

export const USER_HEADER = "X-Agentuse-User";

export class AgentuseError extends Error {
  constructor(status, message) {
    super(`agentuse: ${status} ${message}`);
    this.name = "AgentuseError";
    this.status = status;
  }
}

function parameter(key, value) {
  const parts = key === "path" ? String(value).split("/") : [String(value)];
  if (value == null || parts.some((part) => !part || part === "." || part === "..")) {
    throw new TypeError(`Invalid path parameter ${key}`);
  }
  return parts.map(encodeURIComponent).join("/");
}

async function* multipart(boundary, { file: { filename, stream }, ...fields }) {
  for (const [key, value] of Object.entries(fields)) {
    if (value != null)
      yield Buffer.from(`--${boundary}\r\nContent-Disposition: form-data; name="${key}"\r\n\r\n${value}\r\n`);
  }
  yield Buffer.from(
    `--${boundary}\r\nContent-Disposition: form-data; name="file"; filename="${filename}"\r\nContent-Type: application/octet-stream\r\n\r\n`,
  );
  if (stream instanceof Uint8Array) yield stream;
  else yield* typeof stream.stream === "function" ? stream.stream() : stream;
  yield Buffer.from(`\r\n--${boundary}--\r\n`);
}

const accessResources = {
  agents: "Agent",
  devices: "Device",
  assets: "Asset",
  pages: "Page",
  deviceports: "Deviceport",
};

export class Client {
  constructor({ baseUrl, token, source, namespace = "default", fetch: fetchImpl } = {}) {
    if (!baseUrl) throw new Error("agentuse: baseUrl is required");
    this.baseUrl = baseUrl.replace(/\/+$/, "");
    this.token = token;
    this.source = source;
    this.namespace = namespace;
    this._fetch = fetchImpl || globalThis.fetch;
  }

  api(user = null) {
    return new API(this._request.bind(this, user));
  }

  async _request(user, method, route, { path, query, byteRange, body, raw, form, stream }) {
    const params = { namespace: this.namespace, ...path };
    const url = route.replace(/{(\w+)}/g, (_, key) => parameter(key, params[key]));
    const search = new URLSearchParams();
    for (const [key, value] of Object.entries(query || {})) {
      if (value != null) search.set(key, String(value));
    }
    const headers = { Authorization: `Bearer ${this.token}`, Accept: "application/vnd.agentuse.dto+json" };
    if (user) headers[USER_HEADER] = user;
    if (this.source) {
      for (const key of ["Conversation", "Agent", "Session", "Run"]) {
        headers[`X-Agentuse-${key}`] = this.source[`${key.toLowerCase()}_id`];
      }
    }
    if (byteRange != null) headers.Range = byteRange;
    const init = { method, headers };
    if (form) {
      if (!form.file.filename || /[\r\n"\/\\]/.test(form.file.filename)) throw new TypeError("invalid filename");
      const boundary = "agentuse-" + randomBytes(24).toString("hex");
      headers["Content-Type"] = `multipart/form-data; boundary=${boundary}`;
      init.body = multipart(boundary, form);
      init.duplex = "half";
    } else if (raw != null) {
      headers["Content-Type"] = "application/octet-stream";
      init.body = raw;
      init.duplex = "half";
    } else if (body !== undefined) {
      headers["Content-Type"] = "application/json";
      init.body = JSON.stringify(body);
    }
    const suffix = search.toString();
    const res = await this._fetch(this.baseUrl + url + (suffix ? "?" + suffix : ""), init);
    if (stream && res.ok) return res;
    const text = await res.text();
    if (!res.ok) {
      let msg = text || res.statusText;
      try {
        msg = JSON.parse(text).error || msg;
      } catch {}
      throw new AgentuseError(res.status, msg);
    }
    return text ? JSON.parse(text) : undefined;
  }

  me(user) {
    return this.api(user).getCurrentUser();
  }
  listUsers() {
    return this.api().listUsers();
  }
  createUser(body) {
    return this.api().createUser({ body });
  }
  resetUserToken(id) {
    return this.api().resetUserToken({ id });
  }
  serverUpgrades(options) {
    return this.api().listServerUpgrades(options);
  }
  latestServerRelease() {
    return this.api().latestServerRelease();
  }
  startServerUpgrade() {
    return this.api().startServerUpgrade();
  }
  getServerUpgrade(id) {
    return this.api().getServerUpgrade({ id });
  }
  listHarnesses(user) {
    return this.api(user).listHarnesses();
  }

  async getResourceAccess(user, resource, id) {
    if (!Object.hasOwn(accessResources, resource)) throw new TypeError("unsupported access resource");
    return (await this.api(user)[`get${accessResources[resource]}Access`]({ id })).access;
  }

  async setResourceAccess(user, resource, id, access) {
    if (!Object.hasOwn(accessResources, resource)) throw new TypeError("unsupported access resource");
    await this.api(user)[`set${accessResources[resource]}Access`]({ id, body: { access } });
  }

  listAgents(user) {
    return this.api(user).listAgents();
  }
  createAgent(user, body) {
    return this.api(user).createAgent({ body });
  }
  getAgent(user, id) {
    return this.api(user).getAgent({ id });
  }
  publishAgentVersion(user, id, body) {
    return this.api(user).publishAgentVersion({ id, body });
  }
  listAgentVersions(user, id) {
    return this.api(user).listAgentVersions({ id });
  }
  getAgentVersion(user, id, version_id) {
    return this.api(user).getAgentVersion({ id, version_id });
  }
  deleteAgent(user, id) {
    return this.api(user).deleteAgent({ id });
  }

  listDevices(user) {
    return this.api(user).listDevices();
  }
  latestClientRelease(user) {
    return this.api(user).latestClientRelease();
  }
  upgradeDevice(user, id) {
    return this.api(user).upgradeDevice({ id });
  }
  createDevice(user, name, access) {
    return this.api(user).createDevice({ body: { name, access } });
  }
  resetDevice(user, id) {
    return this.api(user).resetDeviceSetup({ id });
  }
  listRuntimeDevices(user) {
    return this.api(user).listRuntimeDevices();
  }
  setDeviceHarnessScope(user, id, harness, scope) {
    return this.api(user).setDeviceHarnessScope({ id, harness, body: { scope } });
  }
  deleteDevice(user, id) {
    return this.api(user).deleteDevice({ id });
  }

  async publishAsset(user, id, base_version, stream, { filename, kind = "file", name, description, access, code }) {
    const file = { filename, stream };
    if (id) {
      if (access !== undefined) throw new TypeError("access is only supported on creation");
      return this.api(user).publishAssetVersion({ id, base_version, file });
    }
    return this.api(user).uploadAsset({ file, kind, name, description, access: JSON.stringify(access), code });
  }
  listAssets(user) {
    return this.api(user).listAssets();
  }
  getAsset(user, id) {
    return this.api(user).getAsset({ id });
  }
  listAssetVersions(user, id) {
    return this.api(user).listAssetVersions({ id });
  }
  getAssetVersion(user, id, version) {
    return this.api(user).getAssetVersion({ id, version });
  }
  downloadAssetVersion(user, id, version) {
    return this.api(user).downloadAssetVersion({ id, version });
  }
  deleteAsset(user, id) {
    return this.api(user).deleteAsset({ id });
  }
  uploadAttachment(user, id, filename, stream) {
    return this.api(user).uploadAttachment({ id, file: { filename: "file", stream }, filename });
  }
  listAttachments(user, id, { limit, cursor } = {}) {
    return this.api(user).listAttachments({ id, limit, cursor });
  }
  getAttachment(user, id, attachment_id) {
    return this.api(user).getAttachment({ id, attachment_id });
  }
  downloadAttachment(user, id, attachment_id) {
    return this.api(user).downloadAttachment({ id, attachment_id });
  }
  deleteAttachment(user, id, attachment_id) {
    return this.api(user).deleteAttachment({ id, attachment_id });
  }

  listConversations(user) {
    return this.api(user).listConversations();
  }
  createConversation(user, body = {}) {
    return this.api(user).createConversation({ body });
  }
  sendMessage(user, id, body) {
    return this.api(user).sendMessage({ id, body });
  }
  getConversationRound(user, id, round) {
    return this.api(user).getConversation({ id, round });
  }
  getConversation(user, id) {
    return this.api(user).getConversation({ id });
  }
  deleteConversation(user, id) {
    return this.api(user).deleteConversation({ id });
  }
  resolveConversation(user, id) {
    return this.api(user).resolveConversation({ id });
  }
  reopenConversation(user, id) {
    return this.api(user).reopenConversation({ id });
  }
  getRun(user, id, run_id) {
    return this.api(user).getRun({ id, run_id });
  }
  cancelRun(user, id, run_id) {
    return this.api(user).cancelRun({ id, run_id });
  }
  replyRunRequest(user, id, run_id, request_id, answer) {
    return this.api(user).answerRunRequest({ id, run_id, request_id, body: { answer } });
  }
  listConversationExecutors(id) {
    return this.api().listConversationExecutors({ id });
  }
  listChildren(user, parent_conversation_id) {
    return this.api(user).listConversations({ parent_conversation_id });
  }
  deleteConversationTree(user, id) {
    return this.api(user).deleteConversation({ id, recursive: true });
  }
  async waitRun(user, conversation, run, { interval = 2000, timeout, returnOnWaiting = false } = {}) {
    const start = Date.now();
    for (;;) {
      const d = await this.getRun(user, conversation, run);
      if (
        ["completed", "failed", "cancelled"].includes(d.run.status) ||
        (returnOnWaiting && d.run.status === "waiting")
      )
        return d;
      if (timeout != null && Date.now() - start >= timeout) throw new Error("agentuse: waitRun timed out");
      await new Promise((r) => setTimeout(r, interval));
    }
  }
  async waitMessageRuns(user, conversation, message, { interval = 2000, timeout } = {}) {
    const start = Date.now();
    for (;;) {
      const d = await this.getConversation(user, conversation);
      const m = d.messages.find((x) => x.id === message);
      const runs = new Map(d.runs.map((r) => [r.id, r]));
      if (
        m &&
        m.to_agent_ids.every((agent) => {
          const error = m.agent_errors?.[agent];
          if (error && !error.uncertain) return true;
          return d.run_inputs.some(
            (input) =>
              input.message_id === message &&
              runs.get(input.run_id)?.agent_id === agent &&
              ["completed", "failed", "cancelled"].includes(runs.get(input.run_id).status),
          );
        })
      )
        return d;
      if (timeout != null && Date.now() - start >= timeout) throw new Error("agentuse: waitMessageRuns timed out");
      await new Promise((r) => setTimeout(r, interval));
    }
  }

  async waitConversation(user, conversationId, { interval = 2000, timeout, returnOnWaiting = false } = {}) {
    const deadline = timeout === undefined ? Infinity : Date.now() + timeout;
    for (;;) {
      const detail = await this.getConversation(user, conversationId);
      if (
        ["idle", "resolved"].includes(detail.conversation.status) ||
        (detail.conversation.status === "waiting" && returnOnWaiting)
      )
        return detail;
      if (Date.now() >= deadline) {
        throw new Error(`agentuse: conversation ${conversationId} still ${detail.conversation.status}`);
      }
      await new Promise((r) => setTimeout(r, interval));
    }
  }
}
