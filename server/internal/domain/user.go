package domain

// User is the control-plane account identity. PasswordHash and AuthVersion
// are internal authentication state and must never be serialized in API output.
type User struct {
	ID           int64  `json:"id"`
	Username     string `json:"username"`
	PasswordHash string `json:"-"`
	Role         string `json:"role"`
	Enabled      bool   `json:"enabled"`
	AuthVersion  int64  `json:"-"`
	MustChangePassword bool `json:"must_change_password"`
}
