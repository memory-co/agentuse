package models

// BuiltinHarnessScope is reserved for instance-wide packages and is never a workspace ID.
const BuiltinHarnessScope = "_platform-harnesses"

type Harness struct {
	ID               string `gorm:"size:36;primaryKey"`
	ScopeID          string `gorm:"size:128;not null;uniqueIndex:harness_scope_name"`
	Name             string `gorm:"size:63;not null;uniqueIndex:harness_scope_name"`
	DefaultVersionID string `gorm:"size:36;not null"`
}

type HarnessVersion struct {
	ID        string `gorm:"size:36;primaryKey"`
	HarnessID string `gorm:"size:36;not null;uniqueIndex:harness_release"`
	Version   string `gorm:"size:100;not null;uniqueIndex:harness_release"`
	FileUseID string `gorm:"size:128;not null"`
	SHA256    string `gorm:"column:sha256;size:64;not null"`
	Revision  string `gorm:"size:64;not null"`
	SizeBytes int64  `gorm:"not null"`
	Manifest  Text   `gorm:"not null"`
	CreatedAt int64  `gorm:"autoCreateTime:false;not null"`
}

type WorkspaceHarness struct {
	WorkspaceID string `gorm:"size:128;primaryKey"`
	Name        string `gorm:"size:63;primaryKey"`
	VersionID   string `gorm:"size:36;not null"`
}
