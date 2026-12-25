package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// runPreServiceStartupCommand handles commands invoked by s6 cont-init scripts.
// These commands must return before the long-running Agent control-plane loop;
// otherwise later cont-init scripts (including GeoIP MMDB bootstrap) never run.
func runPreServiceStartupCommand(args []string) (bool, error) {
	if len(args) != 1 {
		return false, nil
	}
	switch args[0] {
	case "--recover-config-transaction-before-services":
		if err := os.MkdirAll(mihomoHome(), 0700); err != nil {
			return true, fmt.Errorf("create Agent data directory: %w", err)
		}
		if err := recoverInterruptedConfigTransactionBeforeServices(); err != nil {
			return true, fmt.Errorf("recover interrupted config transaction: %w", err)
		}
		// The Mihomo s6 service gate validates this durable state before exec'ing
		// the data-plane process. Initialize it in cont-init (before s6 services start), not in
		// the long-running Agent process. Existing bound volumes without a state
		// are deliberately initialized Locked by this function.
		if err := initializeAgentRuntimeLifecycleState(); err != nil {
			return true, fmt.Errorf("initialize Agent runtime lifecycle before services: %w", err)
		}
		return true, nil
	case "--ensure-v2net-dns-bootstrap-before-services":
		if err := ensureV2NetDNSBootstrapOnDisk(); err != nil {
			return true, err
		}
		return true, nil
	default:
		return false, nil
	}
}

// ensureV2NetDNSBootstrapOnDisk repairs the persistent Mihomo config before
// s6 starts the data plane. It uses no-follow bounded reads and an atomic write.
func ensureV2NetDNSBootstrapOnDisk() error {
	configPath := filepath.Join(mihomoHome(), "config.yaml")
	data, err := readTransactionFileNoFollow(configPath, 2<<20)
	if err != nil {
		return fmt.Errorf("read persistent Mihomo config: %w", err)
	}
	cfg, err := validateMihomoConfigYAML(data)
	if err != nil {
		return fmt.Errorf("validate persistent Mihomo config: %w", err)
	}

	controllerHost := ""
	agentConfigPath := filepath.Join(mihomoHome(), "agent.json")
	agentData, agentErr := readTransactionFileNoFollow(agentConfigPath, 64<<10)
	if agentErr == nil {
		var agentConfig Config
		if err := json.Unmarshal(agentData, &agentConfig); err != nil {
			return fmt.Errorf("decode Agent registration config: %w", err)
		}
		controllerHost = centralHostname(agentConfig.CentralURL)
	} else if !os.IsNotExist(agentErr) {
		return fmt.Errorf("read Agent registration config: %w", agentErr)
	}

	changed := ensureV2NetDirectRule(cfg, controllerHost)
	dnsChanged, err := ensureV2NetDNSBootstrap(cfg, controllerHost)
	if err != nil {
		return fmt.Errorf("enforce controller DNS bootstrap policy: %w", err)
	}
	if !changed && !dnsChanged {
		return nil
	}
	normalized, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("serialize repaired Mihomo config: %w", err)
	}
	if err := atomicWriteFile(configPath, normalized, 0600); err != nil {
		return fmt.Errorf("persist repaired Mihomo config: %w", err)
	}
	return nil
}
