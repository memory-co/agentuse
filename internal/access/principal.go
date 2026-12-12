package access

import "errors"

var ErrAccess = errors.New("execution access is unavailable, expired or outside its scope")

// Principal is derived by Server, never from HTTP source assertions.
type Principal struct {
	Claims       Claims
	DeviceID     string
	DeviceUserID string
	UserID       string // Owner of the conversation being executed.
	RunID        string
	SessionID    string
	ExpiresAt    int64
	Preparing    bool
}
