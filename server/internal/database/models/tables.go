package models

// V1 used unprefixed names. Keep the physical names explicit, including
// irregular plurals and internal tables, across all database drivers.
const DatabaseMajor = 2
const TablePrefix = "v2_"

func (Router) TableName() string                { return TablePrefix + "routers" }
func (Namespace) TableName() string             { return TablePrefix + "namespaces" }
func (NamespaceMember) TableName() string       { return TablePrefix + "namespace_members" }
func (User) TableName() string                  { return TablePrefix + "users" }
func (Operation) TableName() string             { return TablePrefix + "operations" }
func (Setting) TableName() string               { return TablePrefix + "settings" }
func (ServerUpgrade) TableName() string         { return TablePrefix + "server_upgrades" }
func (ResourceMetadata) TableName() string      { return TablePrefix + "resource_metadata" }
func (ResourcePermission) TableName() string    { return TablePrefix + "resource_permissions" }
func (View) TableName() string                  { return TablePrefix + "views" }
func (Device) TableName() string                { return TablePrefix + "devices" }
func (DeviceHarness) TableName() string         { return TablePrefix + "device_harnesses" }
func (DeviceCapability) TableName() string      { return TablePrefix + "device_capabilities" }
func (DeviceCertificate) TableName() string     { return TablePrefix + "device_certificates" }
func (DevicePort) TableName() string            { return TablePrefix + "device_ports" }
func (DevicePortEvent) TableName() string       { return TablePrefix + "device_port_events" }
func (Harness) TableName() string               { return TablePrefix + "harnesses" }
func (HarnessVersion) TableName() string        { return TablePrefix + "harness_versions" }
func (Agent) TableName() string                 { return TablePrefix + "agents" }
func (AgentVersion) TableName() string          { return TablePrefix + "agent_versions" }
func (AgentAsset) TableName() string            { return TablePrefix + "agent_assets" }
func (Conversation) TableName() string          { return TablePrefix + "conversations" }
func (ConversationVoiceCall) TableName() string { return TablePrefix + "conversation_voice_calls" }
func (ConversationMember) TableName() string    { return TablePrefix + "conversation_member" }
func (ConversationAgentBinding) TableName() string {
	return TablePrefix + "conversation_agent_bindings"
}
func (ConversationRound) TableName() string { return TablePrefix + "conversation_rounds" }
func (ConversationRunDelegation) TableName() string {
	return TablePrefix + "conversation_run_delegations"
}
func (Message) TableName() string           { return TablePrefix + "messages" }
func (Inbox) TableName() string             { return TablePrefix + "inbox" }
func (InboxNotification) TableName() string { return TablePrefix + "inbox_notification" }
func (Run) TableName() string               { return TablePrefix + "runs" }
func (RunInput) TableName() string          { return TablePrefix + "run_inputs" }
func (RunEvent) TableName() string          { return TablePrefix + "run_events" }
func (Decision) TableName() string          { return TablePrefix + "decisions" }
func (RunControl) TableName() string        { return TablePrefix + "run_controls" }
func (File) TableName() string              { return TablePrefix + "file" }
func (FileUse) TableName() string           { return TablePrefix + "file_use" }
func (RunFileOutput) TableName() string     { return TablePrefix + "run_file_outputs" }
func (Asset) TableName() string             { return TablePrefix + "asset" }
func (Page) TableName() string              { return TablePrefix + "pages" }
func (PageAsset) TableName() string         { return TablePrefix + "page_assets" }
func (PagePublication) TableName() string   { return TablePrefix + "page_publications" }
func (MetricSeries) TableName() string      { return TablePrefix + "metric_series" }
func (MetricSample) TableName() string      { return TablePrefix + "metric_samples" }
func (Item) TableName() string              { return TablePrefix + "items" }
func (ItemVersion) TableName() string       { return TablePrefix + "item_versions" }
func (ItemUpdate) TableName() string        { return TablePrefix + "item_updates" }
func (ItemUpdateMessage) TableName() string { return TablePrefix + "item_update_messages" }
func (ItemRelation) TableName() string      { return TablePrefix + "item_relations" }
func (ItemFollower) TableName() string      { return TablePrefix + "item_followers" }
func (ItemTag) TableName() string           { return TablePrefix + "item_tags" }
func (ItemTagAssignment) TableName() string { return TablePrefix + "item_tag_assignments" }
func (Node) TableName() string              { return TablePrefix + "nodes" }
func (NodeClosure) TableName() string       { return TablePrefix + "node_closure" }
func (Ingress) TableName() string           { return TablePrefix + "ingresses" }
func (TransactionLock) TableName() string   { return TablePrefix + "store_locks" }
func (ServerExport) TableName() string      { return TablePrefix + "server_exports" }
