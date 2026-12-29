package app

import "testing"

func TestSignalAgentWSConfigAvailableCoalescesPerCurrentSession(t *testing.T) {
	current := &agentWSConnection{configWake: make(chan struct{}, 1)}
	app := &App{agentWSConnections: map[string]*agentWSConnection{"node-a": current}}
	app.signalAgentWSConfigAvailable("node-a")
	app.signalAgentWSConfigAvailable("node-a")
	if got := len(current.configWake); got != 1 {
		t.Fatalf("config wake queue should coalesce duplicate hints; got %d", got)
	}
	app.signalAgentWSConfigAvailable("missing")
	if got := len(current.configWake); got != 1 {
		t.Fatalf("unknown Agent signal changed current session queue; got %d", got)
	}
}
