package app

import (
	"context"
	"fmt"
)

func enqueueBrowserEvent(client *browserEventClient, event map[string]any) (accepted, overflow bool) {
	if client == nil || client.eventQueue == nil {
		return false, false
	}
	if client.ctx != nil {
		select {
		case <-client.ctx.Done():
			return false, false
		default:
		}
	}
	select {
	case client.eventQueue <- event:
		return true, false
	default:
		if client.cancel != nil {
			client.cancel()
		}
		if client.conn != nil {
			_ = client.conn.Close()
		}
		return false, true
	}
}

func (a *App) runBrowserEventWriter(client *browserEventClient) {
	ctx := client.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	for {
		select {
		case <-ctx.Done():
			return
		case event := <-client.eventQueue:
			if ctx.Err() != nil {
				return
			}
			if err := client.writeJSON(event); err != nil {
				fmt.Printf("browser_ws: event write failed user=%q event_type=%v: %v\n", client.username, event["type"], err)
				if client.cancel != nil {
					client.cancel()
				}
				if client.conn != nil {
					_ = client.conn.Close()
				}
				return
			}
		}
	}
}

func (a *App) publishBrowserEvent(event map[string]any) {
	a.browserWSMu.Lock()
	clients := make([]*browserEventClient, 0, len(a.browserWSClients))
	for client := range a.browserWSClients {
		clients = append(clients, client)
	}
	a.browserWSMu.Unlock()
	for _, client := range clients {
		if _, overflow := enqueueBrowserEvent(client, event); overflow {
			fmt.Printf("browser_ws: event queue full; disconnecting slow client user=%q event_type=%v\n", client.username, event["type"])
		}
	}
}
