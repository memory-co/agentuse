"""Convenience methods over the generated AgentUse API."""

import json
import time
from functools import partial

from ._http import USER_HEADER, AgentuseError, request
from .api import (
    API,
    Attachment,
    AttachmentPage,
    ConversationRound,
    Run,
    RunDetail,
    RunInput,
    RunUsage,
    ServerRelease,
    ServerUpgrade,
    ServerUpgradeState,
    Upload,
)

# Keep the original agentuse.client imports available to existing applications.
__all__ = [
    "API",
    "USER_HEADER",
    "AgentuseError",
    "Attachment",
    "AttachmentPage",
    "Client",
    "ConversationRound",
    "Run",
    "RunDetail",
    "RunInput",
    "RunUsage",
    "ServerRelease",
    "ServerUpgrade",
    "ServerUpgradeState",
    "Upload",
]


class Client:
    """agentuse 客户端，不带状态，可以全局共用一个。

    令牌只应保存在后端。管理员可在支持代用户操作的接口上
    传入已加入当前空间的用户 ID。None 表示以令牌持有人的身份执行。
    """

    def __init__(self, base_url, token, timeout=30, source=None, namespace="default"):
        self.namespace = namespace
        self.base_url = base_url.rstrip("/")
        self.source = source
        self.token = token
        self.timeout = timeout

    def api(self, user=None) -> API:
        """Bind the generated operations to this namespace and an optional existing member."""
        return API(partial(request, self, user))

    # auth / users

    def me(self, user):
        return self.api(user).get_current_user()

    def list_users(self):
        return self.api().list_users()

    def create_user(self, name, email, id=None, role=None):
        return self.api().create_user(body=_drop_none(id=id, name=name, email=email, role=role))

    def reset_user_token(self, user_id):
        return self.api().reset_user_token(id=user_id)

    def server_upgrades(self, cursor=None, limit=None) -> ServerUpgradeState:
        return self.api().list_server_upgrades(cursor=cursor, limit=limit)

    def latest_server_release(self) -> ServerRelease:
        return self.api().latest_server_release()

    def start_server_upgrade(self) -> ServerUpgrade:
        return self.api().start_server_upgrade()

    def get_server_upgrade(self, upgrade_id) -> ServerUpgrade:
        return self.api().get_server_upgrade(id=upgrade_id)

    # harnesses

    def list_harnesses(self, user):
        return self.api(user).list_harnesses()

    def _access_method(self, user, resource, action):
        if resource not in {"agents", "devices", "assets", "pages", "deviceports"}:
            raise ValueError("unsupported access resource")
        return getattr(self.api(user), f"{action}_{resource[:-1]}_access")

    def get_resource_access(self, user, resource, resource_id):
        return self._access_method(user, resource, "get")(id=resource_id)["access"]

    def set_resource_access(self, user, resource, resource_id, access):
        self._access_method(user, resource, "set")(id=resource_id, body={"access": access})

    # agents

    def list_agents(self, user):
        return self.api(user).list_agents()

    def create_agent(
        self,
        user,
        name,
        manager,
        executors,
        description=None,
        id=None,
        instructions="",
        assets=None,
        access=None,
        avatar=None,
    ):
        """id 全局唯一，不传时服务生成 ag_xxx。"""
        return self.api(user).create_agent(
            body=_drop_none(
                id=id,
                name=name,
                avatar=avatar,
                manager=manager,
                executors=executors,
                description=description,
                instructions=instructions,
                assets=assets or [],
                access=access,
            )
        )

    def get_agent(self, user, agent_id):
        return self.api(user).get_agent(id=agent_id)

    def publish_agent_version(self, user, agent_id, config):
        return self.api(user).publish_agent_version(id=agent_id, body=config)

    def list_agent_versions(self, user, agent_id):
        return self.api(user).list_agent_versions(id=agent_id)

    def get_agent_version(self, user, agent_id, version_id):
        return self.api(user).get_agent_version(id=agent_id, version_id=version_id)

    def list_assets(self, user):
        return self.api(user).list_assets()

    def list_asset_versions(self, user, asset_id):
        return self.api(user).list_asset_versions(id=asset_id)

    def delete_asset(self, user, asset_id):
        return self.api(user).delete_asset(id=asset_id)

    def delete_agent(self, user, agent_id):
        return self.api(user).delete_agent(id=agent_id)

    # devices

    def list_devices(self, user):
        return self.api(user).list_devices()

    def latest_client_release(self, user):
        return self.api(user).latest_client_release()

    def upgrade_device(self, user, device_id):
        return self.api(user).upgrade_device(id=device_id)

    def create_device(self, user, name=None, access=None):
        """添加一台 device,返回的 setup_command 给用户复制到自己电脑上跑。"""
        return self.api(user).create_device(body=_drop_none(name=name, access=access))

    def reset_device(self, user, device_id):
        return self.api(user).reset_device_setup(id=device_id)

    def list_runtime_devices(self, user):
        return self.api(user).list_runtime_devices()

    def set_device_harness_scope(self, user, device_id, harness, scope):
        return self.api(user).set_device_harness_scope(id=device_id, harness=harness, body={"scope": scope})

    def delete_device(self, user, device_id):
        return self.api(user).delete_device(id=device_id)

    def get_asset(self, user, asset_id):
        return self.api(user).get_asset(id=asset_id)

    def get_asset_version(self, user, asset_id, version):
        return self.api(user).get_asset_version(id=asset_id, version=str(version))

    def publish_asset(
        self,
        user,
        asset_id,
        base_version,
        stream,
        *,
        filename,
        kind="file",
        name=None,
        description=None,
        access=None,
    ):
        """Pass None for asset_id and base_version to create an asset."""
        upload = Upload(filename, stream)
        if asset_id:
            if access is not None:
                raise ValueError("access is only supported on creation")
            return self.api(user).publish_asset_version(id=asset_id, base_version=base_version, file=upload)
        return self.api(user).upload_asset(
            file=upload,
            kind=kind,
            name=name,
            description=description,
            access=json.dumps(access) if access is not None else None,
        )

    def download_asset_version(self, user, asset_id, version):
        """Returns a response stream that the caller must close."""
        return self.api(user).download_asset_version(id=asset_id, version=str(version))

    def upload_attachment(self, user, conversation_id, filename, stream) -> Attachment:
        """Stream a binary file object without buffering it in memory."""
        return self.api(user).upload_attachment(
            id=conversation_id, file=Upload("file", stream), filename=filename
        )

    def list_attachments(self, user, conversation_id, limit=None, cursor=None) -> AttachmentPage:
        return self.api(user).list_attachments(id=conversation_id, cursor=cursor, limit=limit)

    def get_attachment(self, user, conversation_id, attachment_id) -> Attachment:
        return self.api(user).get_attachment(id=conversation_id, attachment_id=attachment_id)

    def download_attachment(self, user, conversation_id, attachment_id):
        """Return a response stream. Use it as a context manager or close it."""
        return self.api(user).download_attachment(id=conversation_id, attachment_id=attachment_id)

    def delete_attachment(self, user, conversation_id, attachment_id):
        return self.api(user).delete_attachment(id=conversation_id, attachment_id=attachment_id)

    # conversations

    def list_conversations(self, user):
        return self.api(user).list_conversations()

    def create_conversation(
        self,
        user,
        prompt=None,
        title=None,
        to_agent_ids=None,
        to_user_ids=None,
        mode=None,
        parent_conversation_id=None,
        executor=None,
    ):
        """创建共享会话；首条消息可指定 Agent 和用户收件人。"""
        return self.api(user).create_conversation(
            body=_drop_none(
                prompt=prompt,
                title=title,
                to_agent_ids=to_agent_ids,
                to_user_ids=to_user_ids,
                mode=mode,
                parent_conversation_id=parent_conversation_id,
                executor=executor,
            )
        )

    def send_message(
        self,
        user,
        conversation_id,
        prompt=None,
        to_agent_ids=None,
        to_user_ids=None,
        attachment_ids=None,
        reply_to_message_id=None,
    ):
        """发送共享消息；返回 message、runs 和 run_inputs。"""
        return self.api(user).send_message(
            id=conversation_id,
            body=_drop_none(
                prompt=prompt,
                to_agent_ids=to_agent_ids,
                to_user_ids=to_user_ids,
                attachment_ids=attachment_ids,
                reply_to_message_id=reply_to_message_id,
            ),
        )

    def get_conversation(self, user, conversation_id):
        """返回 {"conversation": …, "messages": […], "runs": […], "run_inputs": […], "questions": […], "events": […]}。"""
        return self.api(user).get_conversation(id=conversation_id)

    def delete_conversation(self, user, conversation_id):
        return self.api(user).delete_conversation(id=conversation_id)

    def resolve_conversation(self, user, conversation_id):
        """把 idle 的会话标记为已完成;再发消息就重新打开。"""
        return self.api(user).resolve_conversation(id=conversation_id)

    def reopen_conversation(self, user, conversation_id):
        return self.api(user).reopen_conversation(id=conversation_id)

    def get_run(self, user, conversation_id, run_id) -> RunDetail:
        return self.api(user).get_run(id=conversation_id, run_id=run_id)

    def cancel_run(self, user, conversation_id, run_id) -> Run:
        return self.api(user).cancel_run(id=conversation_id, run_id=run_id)

    def reply_run_request(self, user, conversation_id, run_id, request_id, answer):
        return self.api(user).answer_run_request(
            id=conversation_id, run_id=run_id, request_id=request_id, body={"answer": answer}
        )

    def wait_run(
        self, user, conversation_id, run_id, interval=2, timeout=None, return_on_waiting=False
    ) -> RunDetail:
        start = time.monotonic()
        while True:
            detail = self.get_run(user, conversation_id, run_id)
            if detail["run"]["status"] in ("completed", "failed", "cancelled") or (
                return_on_waiting and detail["run"]["status"] == "waiting"
            ):
                return detail
            if timeout is not None and time.monotonic() - start >= timeout:
                raise TimeoutError("agentuse: wait_run timed out")
            time.sleep(interval)

    def wait_message_runs(self, user, conversation_id, message_id, interval=2, timeout=None):
        start = time.monotonic()
        while True:
            detail = self.get_conversation(user, conversation_id)
            message = next((m for m in detail["messages"] if m["id"] == message_id), None)
            if message is not None:
                finished = {
                    r["id"]: r["agent_id"]
                    for r in detail["runs"]
                    if r["status"] in ("completed", "failed", "cancelled")
                }
                settled = {
                    finished[i["run_id"]]
                    for i in detail["run_inputs"]
                    if i["message_id"] == message_id and i["run_id"] in finished
                }
                settled.update(
                    agent
                    for agent, error in message.get("agent_errors", {}).items()
                    if not error.get("uncertain", False)
                )
                if settled.issuperset(message["to_agent_ids"]):
                    return detail
            if timeout is not None and time.monotonic() - start >= timeout:
                raise TimeoutError("agentuse: wait_message_runs timed out")
            time.sleep(interval)

    def list_conversation_executors(self, conversation_id):
        return self.api().list_conversation_executors(id=conversation_id)

    def list_children(self, user, parent_id):
        return self.api(user).list_conversations(parent_conversation_id=parent_id)

    def get_conversation_round(self, user, conversation_id, round_seq):
        """Return the fixed message/execution interval of one conversation-local round."""
        return self.api(user).get_conversation(id=conversation_id, round=round_seq)

    def delete_conversation_tree(self, user, conversation_id):
        return self.api(user).delete_conversation(id=conversation_id, recursive=True)

    def wait_conversation(self, user, conversation_id, interval=2, timeout=None, return_on_waiting=False):
        """轮询直到会话回到 idle(或已完成)或在等回答提问(waiting),返回最后一次 get_conversation 的结果。超时抛 TimeoutError。"""
        deadline = None if timeout is None else time.monotonic() + timeout
        while True:
            detail = self.get_conversation(user, conversation_id)
            if detail["conversation"]["status"] in ("idle", "resolved") or (
                detail["conversation"]["status"] == "waiting" and (return_on_waiting)
            ):
                return detail
            if deadline is not None and time.monotonic() >= deadline:
                raise TimeoutError(
                    f"agentuse: conversation {conversation_id} still {detail['conversation']['status']}"
                )
            time.sleep(interval)


def _drop_none(**kw):
    return {k: v for k, v in kw.items() if v is not None}
