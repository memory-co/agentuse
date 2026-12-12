"""agentuse HTTP API 的薄封装，只用标准库。接口见 docs/server/conversations.md。"""

import json
import secrets
import time
import urllib.error
import urllib.parse
import urllib.request
from typing import TypedDict, Literal, Optional, List

class _AttachmentOptional(TypedDict, total=False):
    device_id: str
    created_by_run_id: str
    created_by_agent_id: str


class Attachment(_AttachmentOptional):
    id: str
    conversation_id: str
    relative_path: str
    version: int
    filename: str
    content_type: str
    size_bytes: int
    sha256: str
    created_by: str
    source: Literal["user", "device"]
    created_at: int
    download_path: str


class AttachmentPage(TypedDict):
    attachments: List[Attachment]
    next_cursor: Optional[str]


class RunUsage(TypedDict):
    input_tokens: Optional[int]
    output_tokens: Optional[int]
    cache_read_tokens: Optional[int]
    cache_write_tokens: Optional[int]


class ServerUpgrade(TypedDict):
    id: str
    from_version: str
    target_version: str
    status: Literal["checking", "downloading", "prepared", "installing", "restarting", "succeeded", "failed", "unchanged"]
    release_url: str
    downloaded_bytes: int
    total_bytes: int
    error: str
    requested_by: str
    created_at: int
    updated_at: int
    completed_at: Optional[int]


class ServerUpgradeState(TypedDict):
    current_version: str
    platform: str
    supported: bool
    reason: str
    active: Optional[ServerUpgrade]
    upgrades: List[ServerUpgrade]
    next_cursor: Optional[str]


class ServerRelease(TypedDict):
    version: str
    current_version: str
    available: bool
    url: str
    notes: str
    published_at: str


class Run(TypedDict, total=False):
    id: str
    conversation_id: str
    first_message_id: str
    agent_id: str
    agent_version_id: str
    device_id: str
    session_id: str
    harness: str
    harness_revision: str
    model: Optional[str]
    usage: Optional[RunUsage]
    status: Literal["running", "waiting", "completed", "failed", "cancelled"]
    result_message_id: str
    output: str
    error: str
    result: dict
    created_at: int
    updated_at: int

class RunInput(TypedDict):
    run_id: str
    input_id: str
    message_id: str
    created_at: int

class _RoundOptional(TypedDict, total=False):
    end_message_seq: int
    finished_at: int
    parent_delivery: Literal["pending", "delivered", "failed"]
    parent_message_id: str
    parent_delivery_error: str


class ConversationRound(_RoundOptional):
    conversation_id: str
    seq: int
    start_message_seq: int
    created_at: int


class RunDetail(TypedDict):
    inputs: List[RunInput]
    run: Run
    events: List[dict]


USER_HEADER = "X-Agentuse-User"


class AgentuseError(Exception):
    """非 2xx 响应。status 是 HTTP 状态码,message 是响应里的 error。"""

    def __init__(self, status, message):
        super().__init__(f"agentuse: {status} {message}")
        self.status = status
        self.message = message


class Client:
    """agentuse 客户端，不带状态，可以全局共用一个。

    token 是 admin 令牌(服务密钥),只能放在网站后端。
    除了用户管理，每个方法第一个参数是网站的 user id,请求带 X-Agentuse-User
    按那个用户的身份执行;传 None 就是 admin 本身。
    """

    def __init__(self, base_url, token, timeout=30, source=None, namespace="default"):
        self.namespace = namespace
        self.base_url = base_url.rstrip("/")
        self.source = source
        self.token = token
        self.timeout = timeout

    def _path(self, path):
        resource = path.split("?", 1)[0].split("/")[2]
        if resource not in {"agents", "devices", "assets", "pages", "deviceports", "conversations", "harnesses", "issues", "models"}:
            return path
        suffix = path[len("/api/") + len(resource):]
        if resource == "issues":
            resource = "items"
        return f"/apis/agentuse.net/v1/namespaces/{_q(self.namespace)}/{resource}{suffix}"

    def _source_headers(self):
        if self.source is None:
            return {}
        return {"X-Agentuse-Conversation": self.source["conversation_id"], "X-Agentuse-Agent": self.source["agent_id"], "X-Agentuse-Session": self.source["session_id"], "X-Agentuse-Run": self.source["run_id"]}

    def _request(self, method, path, user=None, body=None, extra_headers=None):
        headers = {**self._source_headers(), **(extra_headers or {}), "Authorization": f"Bearer {self.token}", "Accept": "application/vnd.agentuse.dto+json"}
        if user:
            headers[USER_HEADER] = user
        data = None
        if body is not None:
            data = json.dumps(body).encode()
            headers["Content-Type"] = "application/json"
        req = urllib.request.Request(self.base_url + self._path(path), data=data, headers=headers, method=method)
        try:
            with urllib.request.urlopen(req, timeout=self.timeout) as resp:
                raw = resp.read()
        except urllib.error.HTTPError as e:
            raw = e.read()
            try:
                msg = json.loads(raw).get("error") or e.reason
            except ValueError:
                msg = raw.decode(errors="replace") or e.reason
            raise AgentuseError(e.code, msg) from None
        return json.loads(raw) if raw else None

    # auth / users

    def me(self, user):
        return self._request("GET", "/api/me", user)

    def list_users(self):
        return self._request("GET", "/api/users")

    def create_user(self, name, email, id=None, role=None):
        return self._request("POST", "/api/users", None, _drop_none(id=id, name=name, email=email, role=role))

    def reset_user_token(self, user_id):
        return self._request("POST", f"/api/users/{_q(user_id)}/token")

    def server_upgrades(self, cursor=None, limit=None) -> ServerUpgradeState:
        query = urllib.parse.urlencode(_drop_none(cursor=cursor, limit=limit))
        return self._request("GET", "/api/upgrades" + ("?" + query if query else ""))

    def latest_server_release(self) -> ServerRelease:
        return self._request("GET", "/api/upgrades/latest")

    def start_server_upgrade(self) -> ServerUpgrade:
        return self._request("POST", "/api/upgrades")

    def get_server_upgrade(self, upgrade_id) -> ServerUpgrade:
        return self._request("GET", f"/api/upgrades/{_q(upgrade_id)}")

    # harnesses

    def list_harnesses(self, user):
        return self._request("GET", "/api/harnesses", user)

    @staticmethod
    def _access_path(resource, resource_id):
        if resource not in {"agents", "devices", "assets", "pages", "deviceports"}:
            raise ValueError("unsupported access resource")
        return f"/api/{resource}/{_q(resource_id)}/access"

    def get_resource_access(self, user, resource, resource_id):
        return self._request("GET", self._access_path(resource, resource_id), user)["access"]

    def set_resource_access(self, user, resource, resource_id, access):
        self._request("PUT", self._access_path(resource, resource_id), user, {"access": access})

    # agents

    def list_agents(self, user):
        return self._request("GET", "/api/agents", user)

    def create_agent(self, user, name, manager, executors, description=None, id=None, instructions="", assets=None, access=None):
        """id 全局唯一，不传时服务生成 ag_xxx。"""
        return self._request(
            "POST", "/api/agents", user, _drop_none(id=id, name=name, manager=manager, executors=executors, description=description, instructions=instructions, assets=assets or [], access=access)
        )

    def get_agent(self, user, agent_id):
        return self._request("GET", f"/api/agents/{_q(agent_id)}", user)

    def publish_agent_version(self, user, agent_id, config):
        return self._request("POST", f"/api/agents/{_q(agent_id)}/versions", user, config)

    def list_agent_versions(self, user, agent_id):
        return self._request("GET", f"/api/agents/{_q(agent_id)}/versions", user)

    def get_agent_version(self, user, agent_id, version_id):
        return self._request("GET", f"/api/agents/{_q(agent_id)}/versions/{_q(version_id)}", user)

    def list_assets(self, user):
        return self._request("GET", "/api/assets", user)

    def list_asset_versions(self, user, asset_id):
        return self._request("GET", f"/api/assets/{_q(asset_id)}/versions", user)

    def delete_asset(self, user, asset_id):
        return self._request("DELETE", f"/api/assets/{_q(asset_id)}", user)

    def delete_agent(self, user, agent_id):
        self._request("DELETE", f"/api/agents/{_q(agent_id)}", user)

    # devices

    def list_devices(self, user):
        return self._request("GET", "/api/devices", user)

    def latest_client_release(self, user):
        return self._request("GET", "/api/devices/latest-release", user)

    def upgrade_device(self, user, device_id):
        return self._request("POST", f"/api/devices/{_q(device_id)}/upgrade", user)

    def create_device(self, user, name=None, access=None):
        """添加一台 device,返回的 setup_command 给用户复制到自己电脑上跑。"""
        return self._request("POST", "/api/devices", user, _drop_none(name=name, access=access))

    def reset_device(self, user, device_id):
        return self._request("POST", f"/api/devices/{_q(device_id)}/reset", user)

    def list_runtime_devices(self, user):
        return self._request("GET", "/api/devices/runtimes", user)

    def set_device_harness_scope(self, user, device_id, harness, scope):
        return self._request(
            "PUT", f"/api/devices/{_q(device_id)}/harnesses/{_q(harness)}", user, {"scope": scope}
        )

    def delete_device(self, user, device_id):
        self._request("DELETE", f"/api/devices/{_q(device_id)}", user)

    def _attachment_request(self, method, path, user, body=None, content_type=None):
        headers = {**self._source_headers(), "Authorization": f"Bearer {self.token}"}
        if user:
            headers[USER_HEADER] = user
        if content_type:
            headers["Content-Type"] = content_type
        req = urllib.request.Request(self.base_url + self._path(path), data=body, headers=headers, method=method)
        try:
            return urllib.request.urlopen(req, timeout=self.timeout)
        except urllib.error.HTTPError as e:
            with e:
                raw = e.read()
            try:
                msg = json.loads(raw).get("error") or e.reason
            except ValueError:
                msg = raw.decode(errors="replace") or e.reason
            raise AgentuseError(e.code, msg) from None

    def get_asset(self, user, asset_id):
        return self._request("GET", f"/api/assets/{_q(asset_id)}", user)

    def get_asset_version(self, user, asset_id, version):
        return self._request("GET", f"/api/assets/{_q(asset_id)}/versions/{_q(version)}", user)

    def publish_asset(self, user, asset_id, base_version, stream, *, filename, kind="file",
                      name=None, description=None, access=None):
        """Pass None for asset_id and base_version to create an asset."""
        if not filename or any(c in filename for c in '\r\n"/\\'):
            raise ValueError("invalid filename")
        if asset_id and access is not None:
            raise ValueError("access is only supported on creation")
        fields = {"base_version": base_version} if asset_id else _drop_none(
            kind=kind, name=name, description=description, access=json.dumps(access) if access is not None else None)
        boundary = "agentuse-" + secrets.token_hex(24)

        def body():
            for key, value in fields.items():
                yield (f'--{boundary}\r\nContent-Disposition: form-data; name="{key}"\r\n\r\n{value}\r\n').encode()
            yield (f'--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="{filename}"\r\n'
                   'Content-Type: application/octet-stream\r\n\r\n').encode()
            while True:
                chunk = stream.read(65536)
                if not chunk:
                    break
                yield chunk
            yield f'\r\n--{boundary}--\r\n'.encode()
        path = f"/api/assets/{_q(asset_id)}/versions" if asset_id else "/api/assets/upload"
        with self._attachment_request("POST", path, user, body(), f"multipart/form-data; boundary={boundary}") as resp:
            return json.load(resp)

    def download_asset_version(self, user, asset_id, version):
        """Returns a response stream that the caller must close."""
        return self._attachment_request("GET", f"/api/assets/{_q(asset_id)}/versions/{_q(version)}/content", user)

    def upload_attachment(self, user, conversation_id, filename, stream) -> Attachment:
        """Stream a binary file object without buffering it in memory."""
        boundary = "agentuse-" + secrets.token_hex(24)
        def body():
            yield (f'--{boundary}\r\nContent-Disposition: form-data; name="filename"\r\n\r\n'
                   f'{filename}\r\n--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="file"\r\n'
                   'Content-Type: application/octet-stream\r\n\r\n').encode()
            while True:
                chunk = stream.read(65536)
                if not chunk:
                    break
                yield chunk
            yield f'\r\n--{boundary}--\r\n'.encode()
        with self._attachment_request("POST", f"/api/conversations/{_q(conversation_id)}/attachments", user,
                                      body(), f"multipart/form-data; boundary={boundary}") as resp:
            return json.load(resp)

    def list_attachments(self, user, conversation_id, limit=None, cursor=None) -> AttachmentPage:
        query = urllib.parse.urlencode(_drop_none(limit=limit, cursor=cursor))
        return self._request("GET", f"/api/conversations/{_q(conversation_id)}/attachments?{query}", user)

    def get_attachment(self, user, conversation_id, attachment_id) -> Attachment:
        return self._request("GET", f"/api/conversations/{_q(conversation_id)}/attachments/{_q(attachment_id)}", user)

    def download_attachment(self, user, conversation_id, attachment_id):
        """Return a response stream. Use it as a context manager or close it."""
        return self._attachment_request("GET", f"/api/conversations/{_q(conversation_id)}/attachments/{_q(attachment_id)}/content", user)

    def delete_attachment(self, user, conversation_id, attachment_id):
        self._request("DELETE", f"/api/conversations/{_q(conversation_id)}/attachments/{_q(attachment_id)}", user)

    # conversations

    def list_conversations(self, user):
        return self._request("GET", "/api/conversations", user)

    def create_conversation(self, user, prompt=None, title=None, to_agent_ids=None, to_user_ids=None, mode=None, parent_conversation_id=None, executor=None):
        """创建共享会话；首条消息可指定 Agent 和用户收件人。"""
        return self._request(
            "POST", "/api/conversations", user, _drop_none(prompt=prompt, title=title, to_agent_ids=to_agent_ids, to_user_ids=to_user_ids, mode=mode, parent_conversation_id=parent_conversation_id, executor=executor)
        )

    def send_message(self, user, conversation_id, prompt=None, to_agent_ids=None, to_user_ids=None, attachment_ids=None, reply_to_message_id=None):
        """发送共享消息；返回 message、runs 和 run_inputs。"""
        return self._request(
            "POST", f"/api/conversations/{_q(conversation_id)}/messages", user, _drop_none(prompt=prompt, to_agent_ids=to_agent_ids, to_user_ids=to_user_ids, attachment_ids=attachment_ids, reply_to_message_id=reply_to_message_id)
        )

    def get_conversation(self, user, conversation_id):
        """返回 {"conversation": …, "messages": […], "runs": […], "run_inputs": […], "questions": […], "events": […]}。"""
        return self._request("GET", f"/api/conversations/{_q(conversation_id)}", user)

    def delete_conversation(self, user, conversation_id):
        self._request("DELETE", f"/api/conversations/{_q(conversation_id)}", user)

    def resolve_conversation(self, user, conversation_id):
        """把 idle 的会话标记为已完成;再发消息就重新打开。"""
        return self._request("POST", f"/api/conversations/{_q(conversation_id)}/resolve", user)

    def reopen_conversation(self, user, conversation_id):
        return self._request("POST", f"/api/conversations/{_q(conversation_id)}/reopen", user)

    def get_run(self, user, conversation_id, run_id) -> RunDetail:
        return self._request("GET", f"/api/conversations/{_q(conversation_id)}/runs/{_q(run_id)}", user)

    def cancel_run(self, user, conversation_id, run_id) -> Run:
        return self._request("POST", f"/api/conversations/{_q(conversation_id)}/runs/{_q(run_id)}/cancel", user)


    def reply_run_request(self, user, conversation_id, run_id, request_id, answer):
        return self._request("POST", f"/api/conversations/{_q(conversation_id)}/runs/{_q(run_id)}/requests/{_q(request_id)}/reply", user, {"answer": answer})

    def wait_run(self, user, conversation_id, run_id, interval=2, timeout=None, return_on_waiting=False) -> RunDetail:
        start = time.monotonic()
        while True:
            detail = self.get_run(user, conversation_id, run_id)
            if detail["run"]["status"] in ("completed", "failed", "cancelled") or (return_on_waiting and detail["run"]["status"] == "waiting"):
                return detail
            if timeout is not None and time.monotonic() - start >= timeout:
                raise TimeoutError("agentuse: wait_run timed out")
            time.sleep(interval)

    def wait_message_runs(self, user, conversation_id, message_id, interval=2, timeout=None):
        start = time.monotonic()
        while True:
            detail = self.get_conversation(user, conversation_id)
            message = next((m for m in detail["messages"] if m["id"] == message_id), None)
            runs = {r["id"]: r for r in detail["runs"]}
            def settled(agent):
                error = message.get("agent_errors", {}).get(agent)
                if error and not error.get("uncertain", False):
                    return True
                return any(i["message_id"] == message_id and
                           runs[i["run_id"]]["agent_id"] == agent and
                           runs[i["run_id"]]["status"] in ("completed", "failed", "cancelled")
                           for i in detail["run_inputs"])
            if message is not None and all(settled(a) for a in message["to_agent_ids"]):
                return detail
            if timeout is not None and time.monotonic() - start >= timeout:
                raise TimeoutError("agentuse: wait_message_runs timed out")
            time.sleep(interval)

    def list_conversation_executors(self, conversation_id):
        return self._request("GET", f"/api/conversations/{_q(conversation_id)}/executors", None)

    def list_children(self, user, parent_id):
        return self._request("GET", f"/api/conversations?parent_conversation_id={_q(parent_id)}", user)

    def get_conversation_round(self, user, conversation_id, round_seq):
        """Return the fixed message/execution interval of one conversation-local round."""
        return self._request("GET", f"/api/conversations/{_q(conversation_id)}?round={_q(round_seq)}", user)

    def delete_conversation_tree(self, user, conversation_id):
        self._request("DELETE", f"/api/conversations/{_q(conversation_id)}?recursive=true", user)

    def wait_conversation(self, user, conversation_id, interval=2, timeout=None, return_on_waiting=False):
        """轮询直到会话回到 idle(或已完成)或在等回答提问(waiting),返回最后一次 get_conversation 的结果。超时抛 TimeoutError。"""
        deadline = None if timeout is None else time.monotonic() + timeout
        while True:
            detail = self.get_conversation(user, conversation_id)
            if detail["conversation"]["status"] in ("idle", "resolved") or (detail["conversation"]["status"] == "waiting" and (return_on_waiting)):
                return detail
            if deadline is not None and time.monotonic() >= deadline:
                raise TimeoutError(f"agentuse: conversation {conversation_id} still {detail['conversation']['status']}")
            time.sleep(interval)


def _q(s):
    return urllib.parse.quote(str(s), safe="")


def _drop_none(**kw):
    return {k: v for k, v in kw.items() if v is not None}
