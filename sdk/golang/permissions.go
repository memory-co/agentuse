package agentuse

// AccessSubject.Name is the stable user ID. NamespaceMembers always refers to
// the resource's own namespace and never accepts a name.
type AccessSubject struct {
	Kind string `json:"kind" enum:"User,NamespaceMembers"`
	Name string `json:"name,omitempty"`
}

type AccessGrant struct {
	Subject AccessSubject `json:"subject"`
	Role    string        `json:"role" enum:"viewer,user,editor"`
}

type ResourceAccess struct {
	Access []AccessGrant `json:"access" nullable:"false"`
}

// AccessInfo describes the current user's access without identifying other members.
type AccessInfo struct {
	AccessRole    string `json:"access_role,omitempty" enum:"owner,editor,user,viewer"`
	NamespaceRole string `json:"namespace_role,omitempty" enum:"editor,user,viewer"`
	Shared        bool   `json:"shared,omitempty"`
}
