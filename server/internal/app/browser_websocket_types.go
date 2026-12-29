package app

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	browserEventsMaxMessageBytes = 4 << 20
	browserEventsRPCTimeout = 30 * time.Second
	browserEventsRPCReadsPerConnection = 4
)

type browserWSTicket struct {
	Username    string
	AuthVersion int64
	ExpiresAt   time.Time
}

type browserRPCJob struct {
	requestID string
	rpcType   string
	readOnly  bool
	ctx       context.Context
	cancel    context.CancelFunc
	deadlineResponseOnce *sync.Once
	enqueuedAt time.Time
	run       func(context.Context)
}

type browserEventClient struct {
	conn        *websocket.Conn
	username    string
	authVersion int64
	ctx         context.Context
	cancel      context.CancelFunc
	rpcQueue    chan browserRPCJob
	// eventQueue isolates Agent/HTTP event producers from slow browser sockets.
	// A full queue closes the client so it reconnects and reloads an authoritative snapshot.
	eventQueue  chan map[string]any
	mu          sync.Mutex
	backgroundWG sync.WaitGroup
}

type browserControlMessage struct {
	Type            string          `json:"type"`
	RequestID       string          `json:"request_id"`
	TaskID          string          `json:"task_id"`
	MachineCode     string          `json:"machine_code"`
	Remark          string          `json:"remark"`
	ProxyID         string          `json:"proxy_id"`
	ProxyPayload    json.RawMessage `json:"proxy"`
	YAML            string          `json:"yaml"`
	ImportContent   string          `json:"content"`
	Version         string          `json:"version"`
	TemplateVersion int             `json:"template_version"`
	SHA256          string          `json:"sha256"`
	Config          string          `json:"config"`
	ConfigYAML      string          `json:"config_yaml"`
	CandidateSHA256 string          `json:"candidate_sha256"`
	Note            string          `json:"note"`
	Confirm         bool            `json:"confirm"`
	PasswordOld     string          `json:"old"`
	PasswordNew     string          `json:"new"`
}

type browserEventClientContextKey struct{}

