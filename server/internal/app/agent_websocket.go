package app

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	agentWSMaxMessageBytes  = 16 << 10
	agentWSPingInterval     = 30 * time.Second
	agentWSHeartbeatTTL     = 5 * time.Minute
	agentWSMaxVersionBytes  = 128
	agentWSMaxErrorBytes    = 2048
)

var agentWSUpgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	// Agent clients do not need browser Origin headers. Reject browser-originated
	// connections rather than accepting arbitrary cross-site WebSocket requests.
	CheckOrigin: func(r *http.Request) bool {
		return strings.TrimSpace(r.Header.Get("Origin")) == ""
	},
}

func closeAgentWebSocket(conn *websocket.Conn, reason string) {
	if conn == nil {
		return
	}
	_ = conn.WriteControl(
		websocket.CloseMessage,
		websocket.FormatCloseMessage(websocket.CloseNormalClosure, reason),
		time.Now().Add(time.Second),
	)
	_ = conn.Close()
}

type agentWSConnection struct {
	conn *websocket.Conn
	cancel context.CancelFunc
	machineCode string
	backgroundWG sync.WaitGroup
	telemetryQueue chan agentTelemetryPersistRequest
	configWake chan struct{}
	heartbeatReady chan struct{}
	heartbeatReadyOnce sync.Once
}

func runAgentWSPingLoop(ctx context.Context, conn *websocket.Conn, machineCode string, interval time.Duration) {
	if interval <= 0 {
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			// Gorilla permits WriteControl concurrently with the session's data
			// writer. A bounded Ping keeps half-open Agent sessions detectable
			// without serializing heartbeat/config traffic behind a data write.
			if err := conn.WriteControl(websocket.PingMessage, []byte("s5m-agent"), time.Now().Add(5*time.Second)); err != nil {
				fmt.Printf("agent_ws: ping failed machine_code=%q: %s\n", machineCode, safeAgentWebSocketError("发送心跳探测", err))
				_ = conn.Close()
				return
			}
		}
	}
}

// agentServerWSWriteLocks serializes data frames per socket. Gorilla WebSocket
// permits one concurrent writer; Ping/Close control frames remain on WriteControl.
var agentServerWSWriteLocks sync.Map

func lockAgentServerWSWrite(conn *websocket.Conn) func() {
	value, _ := agentServerWSWriteLocks.LoadOrStore(conn, &sync.Mutex{})
	mutex := value.(*sync.Mutex)
	mutex.Lock()
	return mutex.Unlock
}

func forgetAgentServerWSWriteLock(conn *websocket.Conn) {
	agentServerWSWriteLocks.Delete(conn)
}

// writeAgentWSJSON applies a bounded write deadline to every server-to-Agent
// frame. A slow or half-open peer must not stall command/config handling
// indefinitely or make the control channel appear unresponsive.
func writeAgentWSJSON(conn *websocket.Conn, machineCode string, payload any) error {
	messageType := "unknown"
	switch message := payload.(type) {
	case map[string]any:
		if value, ok := message["type"].(string); ok {
			messageType = value
		}
	case map[string]string:
		if value, ok := message["type"]; ok {
			messageType = value
		}
	}
	unlock := lockAgentServerWSWrite(conn)
	defer unlock()
	if err := conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		fmt.Printf("agent_ws: set write deadline failed machine_code=%q message_type=%q: %s\n", machineCode, messageType, safeAgentWebSocketError("设置写入超时", err))
		return err
	}
	if err := conn.WriteJSON(payload); err != nil {
		fmt.Printf("agent_ws: write failed machine_code=%q message_type=%q: %s\n", machineCode, messageType, safeAgentWebSocketError("发送消息", err))
		return err
	}
	return nil
}
