package models

// Operation records one action against a resource. The actor and conversation
// roles describe the caller, independently of who created the resource.
type Operation struct {
	ID           string `gorm:"size:128;primaryKey"`
	Namespace    string `gorm:"size:128;not null;index:v2_operation_resource,priority:1;index:v2_operation_coordinator,priority:1;index:v2_operation_executor,priority:1"`
	ResourceType string `gorm:"size:64;not null;index:v2_operation_resource,priority:2"`
	ResourceID   string `gorm:"size:128;not null;index:v2_operation_resource,priority:3"`
	Action       string `gorm:"size:64;not null"`

	ActorType                 string `gorm:"size:16;not null"` // user, agent or system
	ActorID                   string `gorm:"size:128;not null"`
	RunID                     string `gorm:"size:128;index"`
	CoordinatorConversationID string `gorm:"size:128;index:v2_operation_coordinator,priority:2"`
	ExecutorConversationID    string `gorm:"size:128;index:v2_operation_executor,priority:2"`

	Status     string `gorm:"size:32;not null"`
	Request    *JSON
	Result     *JSON
	Error      Text
	CreatedAt  int64 `gorm:"autoCreateTime:false;not null;index:v2_operation_resource,priority:4;index:v2_operation_coordinator,priority:3;index:v2_operation_executor,priority:3"`
	UpdatedAt  int64 `gorm:"autoUpdateTime:false;not null"`
	FinishedAt *int64
}
