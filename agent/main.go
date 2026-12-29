package main

import (
	"fmt"
	"os"
)

// Process entry point: startup guards, crash recovery and service assembly.
func main() {
	if handled, err := runPreServiceStartupCommand(os.Args[1:]); handled {
		if err != nil {
			fmt.Fprintf(os.Stderr, "Agent pre-service startup command failed: %v\n", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--validate-data-plane-before-service" {
		if err := validateAgentDataPlaneStart(); err != nil {
			fmt.Fprintf(os.Stderr, "Agent data-plane startup guard rejected service: %v\n", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "--check-controller-dns" {
		if err := checkAgentControlPlaneDNS(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	// Recover an interrupted multi-file config transaction before the Agent
	// reconnects to the controller or accepts another config update.
	if err := os.MkdirAll(mihomoHome(), 0700); err != nil {
		fmt.Fprintf(os.Stderr, "创建 Agent 数据目录失败: %v\n", err)
		os.Exit(1)
	}
	if err := recoverInterruptedConfigTransaction(); err != nil {
		fmt.Fprintf(os.Stderr, "Agent 联合配置事务恢复失败，停止启动以避免使用不一致配置: %v\n", err)
		os.Exit(1)
	}

	go monitorAgentDataPlaneLifecycle()
	go startAgentHTTPServer()
	_ = os.MkdirAll(mihomoHome(), 0700)

	// A single persistent WebSocket carries status, config and command traffic.
	runAgentControlPlaneLoop()
}
