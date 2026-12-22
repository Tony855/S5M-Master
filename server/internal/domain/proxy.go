package domain

// Proxy is a control-plane proxy resource. Authorization relationships are
// persisted separately; these fields are compatibility/presentation metadata.
type Proxy struct {
	ID           int64          `json:"id"`
	Name         string         `json:"name"`
	Mode         string         `json:"-"`
	Type         string         `json:"type"`
	Server       string         `json:"server"`
	Port         int            `json:"port"`
	SourceCIDR   string         `json:"source_cidr"`
	MachineCode  string         `json:"machine_code"`
	MachineCodes []string       `json:"machine_codes"`
	Extra        map[string]any `json:"extra"`
	Enabled      bool           `json:"enabled"`
}
