export * from "./generated.js";
import type {
  UploadBody,
  AccessGrant,
  Agent,
  AgentVersion,
  AnswerRunResponse,
  Asset,
  AssetVersion,
  Attachment,
  AttachmentPage,
  ClientRelease,
  ClientUpgrade,
  Conversation,
  ConversationDetail,
  ConversationExecutor,
  CreateConversationRequest,
  CreateUserRequest,
  CreateConversationResponse,
  CreatedUser,
  Device,
  DeviceHarness,
  Harness,
  MessageRequest,
  PublishAgentVersionRequest,
  Reply,
  Run,
  RunDetail,
  RuntimeDevice,
  ServerRelease,
  ServerUpgrade,
  ServerUpgradeState,
  User,
  UserToken,
  API,
} from "./generated.js";

export declare const USER_HEADER: "X-Agentuse-User";

export declare class AgentuseError extends Error {
  status: number;
  constructor(status: number, message: string);
}

export type AccessResource = "agents" | "devices" | "assets" | "pages" | "deviceports";
export type AccessInfo = Pick<Agent, "access_role" | "namespace_role" | "shared">;
export type HarnessScope = DeviceHarness["scope"];
export type AssetKind = Asset["kind"];
export type ServerUpgradeStatus = ServerUpgrade["status"];
export type AgentConfig = Omit<PublishAgentVersionRequest, "base_version_id">;
export type MessageInput = MessageRequest;
export type UserId = string | null;
export interface WaitOptions {
  interval?: number;
  timeout?: number;
  returnOnWaiting?: boolean;
}
export interface ConversationSource {
  conversation_id: string;
  agent_id: string;
  session_id: string;
  run_id: string;
}
export interface ClientOptions {
  namespace?: string;
  source?: ConversationSource;
  baseUrl: string;
  token: string;
  fetch?: typeof fetch;
}

export interface AssetUpload {
  filename: string;
  code?: string;
  kind?: AssetKind;
  name?: string;
  description?: string;
  access?: AccessGrant[];
}

export declare class Client {
  getRun(user: UserId, conversation: string, run: string): Promise<RunDetail>;
  cancelRun(user: UserId, conversation: string, run: string): Promise<Run>;
  replyRunRequest(
    user: UserId,
    conversation: string,
    run: string,
    request: string,
    answer: unknown,
  ): Promise<AnswerRunResponse>;
  waitRun(user: UserId, conversation: string, run: string, opts?: WaitOptions): Promise<RunDetail>;
  waitMessageRuns(user: UserId, conversation: string, message: string, opts?: WaitOptions): Promise<ConversationDetail>;

  uploadAttachment(user: UserId, conversationId: string, filename: string, stream: UploadBody): Promise<Attachment>;
  listAttachments(
    user: UserId,
    conversationId: string,
    opts?: { limit?: number; cursor?: string },
  ): Promise<AttachmentPage>;
  getAttachment(user: UserId, conversationId: string, id: string): Promise<Attachment>;
  downloadAttachment(user: UserId, conversationId: string, id: string): Promise<Response>;
  deleteAttachment(user: UserId, conversationId: string, id: string): Promise<void>;

  baseUrl: string;
  token: string;
  namespace: string;
  api(user?: UserId): API;
  source?: ConversationSource;
  constructor(opts: ClientOptions);

  me(user: UserId): Promise<User>;
  listUsers(): Promise<User[]>;
  createUser(user: CreateUserRequest): Promise<CreatedUser>;
  resetUserToken(userId: string): Promise<UserToken>;
  serverUpgrades(options?: { cursor?: string; limit?: number }): Promise<ServerUpgradeState>;
  latestServerRelease(): Promise<ServerRelease>;
  startServerUpgrade(): Promise<ServerUpgrade>;
  getServerUpgrade(id: string): Promise<ServerUpgrade>;

  listHarnesses(user: UserId): Promise<Harness[]>;

  listAgents(user: UserId): Promise<Agent[]>;
  createAgent(
    user: UserId,
    agent: Pick<AgentConfig, "name" | "manager" | "executors"> &
      Partial<AgentConfig> & { id?: string; access?: AccessGrant[] },
  ): Promise<Agent>;
  getAgent(user: UserId, agentId: string): Promise<Agent>;
  publishAgentVersion(user: UserId, agentId: string, config: PublishAgentVersionRequest): Promise<AgentVersion>;
  listAgentVersions(user: UserId, agentId: string): Promise<AgentVersion[]>;
  getAgentVersion(user: UserId, agentId: string, versionId: string): Promise<AgentVersion>;
  listAssets(user: UserId): Promise<Asset[]>;
  getAsset(user: UserId, assetId: string): Promise<Asset>;
  listAssetVersions(user: UserId, assetId: string): Promise<AssetVersion[]>;
  getAssetVersion(user: UserId, assetId: string, version: number): Promise<AssetVersion>;
  publishAsset(
    user: UserId,
    assetId: string | null,
    baseVersion: number | null,
    stream: UploadBody,
    input: AssetUpload,
  ): Promise<Asset>;
  downloadAssetVersion(user: UserId, assetId: string, version: number): Promise<Response>;
  deleteAsset(user: UserId, assetId: string): Promise<void>;
  deleteAgent(user: UserId, agentId: string): Promise<void>;

  listDevices(user: UserId): Promise<Device[]>;
  latestClientRelease(user: UserId): Promise<ClientRelease>;
  upgradeDevice(user: UserId, deviceId: string): Promise<ClientUpgrade>;
  createDevice(user: UserId, name?: string, access?: AccessGrant[]): Promise<Device>;
  getResourceAccess(user: UserId, resource: AccessResource, id: string): Promise<AccessGrant[]>;
  setResourceAccess(user: UserId, resource: AccessResource, id: string, access: AccessGrant[]): Promise<void>;
  resetDevice(user: UserId, deviceId: string): Promise<Device>;
  listRuntimeDevices(user: UserId): Promise<RuntimeDevice[]>;
  setDeviceHarnessScope(user: UserId, deviceId: string, harness: string, scope: HarnessScope): Promise<Device>;
  deleteDevice(user: UserId, deviceId: string): Promise<void>;

  listConversations(user: UserId): Promise<Conversation[]>;
  createConversation(user: UserId, req?: CreateConversationRequest): Promise<CreateConversationResponse>;
  /** 返回共享消息和各目标的 runs/run_inputs。 */
  sendMessage(user: UserId, conversationId: string, req: MessageInput): Promise<Reply>;
  getConversation(user: UserId, conversationId: string): Promise<ConversationDetail>;
  getConversationRound(user: UserId, conversationId: string, round: number): Promise<ConversationDetail>;
  deleteConversation(user: UserId, conversationId: string): Promise<void>;
  resolveConversation(user: UserId, conversationId: string): Promise<Conversation>;
  reopenConversation(user: UserId, conversationId: string): Promise<Conversation>;
  listConversationExecutors(conversationId: string): Promise<ConversationExecutor[]>;
  listChildren(user: UserId, parentId: string): Promise<Conversation[]>;
  deleteConversationTree(user: UserId, conversationId: string): Promise<void>;
  waitConversation(user: UserId, conversationId: string, opts?: WaitOptions): Promise<ConversationDetail>;
}
