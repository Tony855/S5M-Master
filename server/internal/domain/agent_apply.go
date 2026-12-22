package domain

// AgentApplySnapshot is an immutable, per-Agent configuration transaction
// snapshot and its durable terminal/activation receipt state.
type AgentApplySnapshot struct {
	AgentID                  string
	Generation               uint64
	RequestID                string
	YAML                     string
	SHA256                   string
	AppliedSHA256            string
	RollbackState            string
	Message                  string
	State                    string
	ActivationState          string
	ActivationFailureMessage string
}
