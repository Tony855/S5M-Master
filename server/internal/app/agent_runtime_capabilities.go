package app

import (
 "s5m-server/internal/agent"
 "gopkg.in/yaml.v3"
)

func validateAgentRuntimeYAMLKeys(node *yaml.Node) error { return agent.ValidateRuntimeYAMLKeys(node) }
func decodeAgentRuntimeCapabilitySnapshot(raw string) (map[string]any,error) { return agent.DecodeRuntimeCapabilitySnapshot(raw) }
func applyAgentRuntimeCapabilities(yml string,status map[string]any) (string,error) { return agent.ApplyRuntimeCapabilities(yml,status) }
