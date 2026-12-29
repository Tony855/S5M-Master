package main

import (
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestAgentWSReadMuxSeparatesAndCoalescesConfigAvailable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}).Upgrade(w, r, nil)
		if err != nil { return }
		defer conn.Close()
		hint := map[string]any{"type":"config.available","request_id":"apply-1","config_generation":7,"sha256":hex.EncodeToString(make([]byte,32))}
		if err := conn.WriteJSON(hint); err != nil { return }
		_ = conn.WriteJSON(hint) // Duplicate hints are coalesced.
		_ = conn.WriteJSON(map[string]any{"type":"heartbeat.ack","id":"hb-1","ok":true})
	}))
	defer server.Close()

	url := "ws" + server.URL[len("http"):]
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil { t.Fatal(err) }
	mux := startAgentWSReadMux(conn)
	defer stopAgentWSReadMux(conn, mux)

	select {
	case <-mux.configAvailable:
	case <-time.After(2*time.Second):
		t.Fatal("config.available hint was not delivered")
	}
	if got := len(mux.configAvailable); got > 1 {
		t.Fatalf("duplicate config.available hints were not coalesced: %d", got)
	}
	var ack struct {
		Type string `json:"type"`
		ID string `json:"id"`
		OK bool `json:"ok"`
	}
	if err := readAgentWSJSONStrict(conn, &ack, 2*time.Second); err != nil {
		t.Fatalf("read heartbeat ACK from single-reader queue: %v", err)
	}
	if ack.Type != "heartbeat.ack" || ack.ID != "hb-1" || !ack.OK {
		t.Fatalf("unexpected response after config hint: %#v", ack)
	}
}

func TestAgentWSReadMuxRejectsInvalidConfigAvailableHint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}).Upgrade(w, r, nil)
		if err != nil { return }
		defer conn.Close()
		_ = conn.WriteJSON(map[string]any{"type":"config.available","request_id":"apply-1","config_generation":0,"sha256":"bad"})
	}))
	defer server.Close()
	url := "ws" + server.URL[len("http"):]
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil { t.Fatal(err) }
	mux := startAgentWSReadMux(conn)
	defer stopAgentWSReadMux(conn, mux)
	var ack struct { Type string `json:"type"` }
	if err := readAgentWSJSONStrict(conn, &ack, 2*time.Second); err == nil {
		t.Fatal("invalid config.available hint should fail the session read")
	}
}
