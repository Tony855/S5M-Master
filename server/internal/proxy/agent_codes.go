package proxy

import (
	"fmt"
	"sort"
	"strings"
)

// NormalizeAgentMachineCodes validates and deterministically orders explicit
// Agent machine-code selections used by proxy authorization operations.
func NormalizeAgentMachineCodes(machineCodes []string) ([]string, error) {
	codes := make([]string, 0, len(machineCodes))
	seen := make(map[string]struct{}, len(machineCodes))
	for _, raw := range machineCodes {
		code := strings.TrimSpace(raw)
		if code == "" || code == "__GLOBAL__" || len(code) > 64 {
			return nil, fmt.Errorf("Agent machine_code 无效")
		}
		for _, ch := range code {
			if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') ||
				(ch >= '0' && ch <= '9') || ch == '_' || ch == '-') {
				return nil, fmt.Errorf("Agent machine_code 无效: %s", code)
			}
		}
		if _, ok := seen[code]; ok {
			return nil, fmt.Errorf("Agent machine_code 重复: %s", code)
		}
		seen[code] = struct{}{}
		codes = append(codes, code)
	}
	sort.Strings(codes)
	return codes, nil
}
