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
	agentWSMaxMessageBytes         = 16 << 10
	agentWSPingInterval    = 30 * time.Second
	agentWSHeartbeatTTL    = 5 * time.Minute
	agentWSMaxVersionBytes = 128
	agentWSMaxErrorBytes   = 2048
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
	conn         *websocket.Conn
	cancel       context.CancelFunc
	machineCode  string
	backgroundWG sync.WaitGroup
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
				fmt.Printf("agent_ws: ping failed machine_code=%q: %s\\n", machineCode, safeAgentWebSocketError("发送心跳探测", err))
				_ = conn.Close()
				return
			}
		}
	}
}








// writeAgentWSJSON applies a bounded write deadline to every server-to-Agent
// frame. Without this, a slow or half-open peer can stall command/config handling
// indefinitely and make the control channel appear unresponsive.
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





// sendAgentWSConfig returns only the configuration assigned to the authenticated machine.
// buildAgentApplyYAML creates the exact per-Agent runtime candidate from the
// administrator-saved draft and current authorization/runtime inputs. It never
// persists a draft or creates an Apply generation.


// createAgentApplySnapshot is the sole administrator-approved snapshot creation
// path. The authorization revision is checked again under the identity lock in
// PostgreSQL to close the candidate-generation/revocation race.

// validatePendingAgentApplyGeneration prevents a durable but stale Master
// snapshot from being redelivered after the Agent has already advanced its
// local lifecycle. The immediately preceding authenticated heartbeat supplies
// a fresh state report; unknown or stale reports fail closed.


// sendAgentWSConfig is read-only with respect to Apply transactions. It can
// redeliver one exact pending snapshot or report the already-active generation;
// only the administrator Apply action may allocate a new generation.


// ackAgentWSApply binds the receipt to the authenticated WebSocket machine identity.




// ackAgentWSActivated records the second, post-readiness receipt against the
// authenticated WebSocket identity and immutable transaction snapshot.




// sendAgentWSCommand redelivers the persisted pending command until an ACK is stored.


// lockAgentWSCommandContext preserves per-Agent command ordering while allowing
// unrelated Agents to proceed. Waiters can abandon acquisition on cancellation.


// lockAgentWSCommand is retained for context-free tests and lifecycle callers.






// ackAgentWSCommand persists an ACK only for the currently pending command.
// Duplicate ACKs are accepted only when the prior result has the same command ID.



