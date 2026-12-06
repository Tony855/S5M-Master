package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestAgentWebSocketDurablyAcknowledgesApplyBeforeReply(t *testing.T) {
	app, machineCode, token := websocketTestApp(t)
	ctx := context.Background()
	snapshot, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "ws-apply-request", "mixed-port: 7890\n", "", "{}")
	if err != nil { t.Fatal(err) }

	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()
	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil { t.Fatalf("dial authenticated WebSocket: %v", err) }
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3*time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil { t.Fatalf("read welcome: %v", err) }

	message := map[string]any{
		"type":"config.ack", "id":snapshot.RequestID,
		"config_generation":snapshot.Generation, "apply_state":"applied",
		"applied_sha256":snapshot.SHA256, "smartdns_applied_sha256":"",
		"rollback_state":"none", "message":"runtime transaction applied",
	}
	if err := conn.WriteJSON(message); err != nil { t.Fatalf("send Apply ACK: %v", err) }
	var ack map[string]any
	if err := conn.ReadJSON(&ack); err != nil { t.Fatalf("read durable ACK response: %v", err) }
	if ack["type"]!="config.acknowledged" || ack["id"]!=snapshot.RequestID || ack["ok"]!=true ||
		ack["config_generation"]!=float64(snapshot.Generation) {
		t.Fatalf("unexpected Apply ACK response: %#v",ack)
	}
	active, err := app.store.LatestAcknowledgedAgentApplySnapshot(ctx,machineCode)
	if err != nil { t.Fatal(err) }
	if active==nil || active.Generation!=snapshot.Generation || active.SHA256!=snapshot.SHA256 {
		t.Fatalf("Master replied before durable Apply ACK was visible: %+v",active)
	}
}
