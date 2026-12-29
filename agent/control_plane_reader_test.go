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


func TestAgentWSReadMuxResponseQueueOverflowFailsClosed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}).Upgrade(w, r, nil)
		if err != nil { return }
		defer conn.Close()
		for i := 0; i < 17; i++ {
			if err := conn.WriteJSON(map[string]any{"type":"heartbeat.ack","id":i,"ok":true}); err != nil { return }
		}
		<-r.Context().Done()
	}))
	defer server.Close()
	url := "ws" + server.URL[len("http"):]
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil { t.Fatal(err) }
	mux := startAgentWSReadMux(conn)
	defer stopAgentWSReadMux(conn, mux)

	// The bounded queue holds 16 response frames. The 17th frame must fail
	// the reader explicitly instead of being silently dropped or blocking it.
	for i := 0; i < 16; i++ {
		var response struct {
			Type string `json:"type"`
			ID int `json:"id"`
			OK bool `json:"ok"`
		}
		if err := readAgentWSJSONStrict(conn, &response, 2*time.Second); err != nil {
			t.Fatalf("read queued response %d: %v", i, err)
		}
		if response.Type != "heartbeat.ack" || response.ID != i || !response.OK {
			t.Fatalf("response order changed at %d: %#v", i, response)
		}
	}
	var overflow struct { Type string `json:"type"` }
	if err := readAgentWSJSONStrict(conn, &overflow, 2*time.Second); err == nil {
		t.Fatal("response queue overflow must terminate the reader with an explicit error")
	}
}

func TestAgentWSReadMuxStopJoinsReaderAndUnregistersConnection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}).Upgrade(w, r, nil)
		if err != nil { return }
		defer conn.Close()
		<-r.Context().Done()
	}))
	defer server.Close()
	url := "ws" + server.URL[len("http"):]
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil { t.Fatal(err) }
	mux := startAgentWSReadMux(conn)
	stopAgentWSReadMux(conn, mux)
	select {
	case <-mux.done:
	default:
		t.Fatal("stopAgentWSReadMux returned before the sole reader exited")
	}
	if _, ok := agentWSReadMuxes.Load(conn); ok {
		t.Fatal("stopped reader mux remained registered for the connection")
	}
}

func TestAgentWSReadMuxRejectsAmbiguousOrUnknownConfigAvailableHint(t *testing.T) {
	cases := []struct { name, payload string }{
		{name: "duplicate type key", payload: `{"type":"config.available","type":"config.available","request_id":"apply-1","config_generation":7,"sha256":"0000000000000000000000000000000000000000000000000000000000000000"}`},
		{name: "duplicate discriminator disguising another response", payload: `{"type":"config.available","type":"heartbeat.ack","id":"hb-1","ok":true,"request_id":"apply-1","config_generation":7,"sha256":"0000000000000000000000000000000000000000000000000000000000000000"}`},
		{name: "unknown field", payload: `{"type":"config.available","request_id":"apply-1","config_generation":7,"sha256":"0000000000000000000000000000000000000000000000000000000000000000","unexpected":true}`},
		{name: "trailing JSON value", payload: `{"type":"config.available","request_id":"apply-1","config_generation":7,"sha256":"0000000000000000000000000000000000000000000000000000000000000000"} {}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := (&websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}).Upgrade(w, r, nil)
				if err != nil { return }
				defer conn.Close()
				_ = conn.WriteMessage(websocket.TextMessage, []byte(tc.payload))
			}))
			defer server.Close()
			url := "ws" + server.URL[len("http"): ]
			conn, _, err := websocket.DefaultDialer.Dial(url, nil)
			if err != nil { t.Fatal(err) }
			mux := startAgentWSReadMux(conn)
			defer stopAgentWSReadMux(conn, mux)
			var response struct { Type string `json:"type"` }
			if err := readAgentWSJSONStrict(conn, &response, 2*time.Second); err == nil {
				t.Fatal("ambiguous or unknown config.available frame must fail closed")
			}
		})
	}
}
