package main

import (
	"fmt"
	"net/http"
)

// Register the existing device page and API routes, then serve on port 80.
func startAgentHTTPServer() {
		http.HandleFunc("/", serveAgentRegistrationPage)
		http.Handle("/assets/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
			http.StripPrefix("/assets/", http.FileServer(http.Dir("/app/assets"))).ServeHTTP(w, r)
		}))

		// ====== 提供前端页面的 API ======
		http.HandleFunc("/api/machine-id", machineIDHandler)
		http.HandleFunc("/api/hostname", hostnameHandler)

		http.HandleFunc("/api/config", agentConfigHandler)
		http.HandleFunc("/api/support-links", supportLinksHandler)

		http.HandleFunc("/api/bind", agentBindHandler)
		fmt.Println("Agent Web 服务已启动: :80")
		server := newAgentHTTPServer(http.DefaultServeMux)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Println("Agent Web 服务启动失败:", err)
		}
	}
