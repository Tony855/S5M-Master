package main

// Config is the durable Agent-to-Master binding identity.
type Config struct {
	CentralURL string `json:"central_url"`
	Token      string `json:"token"`
	AgentID    string `json:"agent_id,omitempty"`
	MachineCode string `json:"machine_code,omitempty"`
}

