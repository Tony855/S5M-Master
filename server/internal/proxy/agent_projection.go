package proxy

import "s5m-server/internal/domain"

// FilterProxiesForAgent projects an explicit authorization snapshot onto a
// proxy list. Legacy MachineCode values are ignored; returned copies receive
// the target Agent machine code only for the existing config renderer.
func FilterProxiesForAgent(proxies []domain.Proxy, proxyIDs []int64, machineCode string) []domain.Proxy {
	allowed := make(map[int64]struct{}, len(proxyIDs))
	for _, id := range proxyIDs {
		allowed[id] = struct{}{}
	}
	filtered := make([]domain.Proxy, 0, len(allowed))
	for _, item := range proxies {
		if _, ok := allowed[item.ID]; !ok {
			continue
		}
		item.MachineCode = machineCode
		filtered = append(filtered, item)
	}
	return filtered
}
