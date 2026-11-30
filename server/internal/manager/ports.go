package manager

import (
	"encoding/json"
	"errors"
	"slices"
)

// Linux subscriptions use the same direct-rule gate as desktop port_scope.rs.
func portsConfiguration(raw []byte) ([]byte, error) {
	var config struct {
		Rules     json.RawMessage `json:"route"`
		Outbounds []struct {
			Type string
			Tag  string
		}
	}
	if err := json.Unmarshal(raw, &config); err != nil {
		return nil, errors.New("invalid route configuration")
	}
	direct := false
	for _, outbound := range config.Outbounds {
		if outbound.Type == "bridge" && outbound.Tag == "BR" {
			return nil, errors.New("configuration is not a Linux port template")
		}
		direct = direct || outbound.Type == "direct" && outbound.Tag == "DR"
	}
	var top map[string]json.RawMessage
	var route map[string]json.RawMessage
	var rules []json.RawMessage
	if !direct || json.Unmarshal(raw, &top) != nil || json.Unmarshal(config.Rules, &route) != nil ||
		json.Unmarshal(route["rules"], &rules) != nil {
		return nil, errors.New("configuration has no supported direct-rule gate")
	}
	target, total := -1, 0
	var replacement []byte
	for i, data := range rules {
		total += portBranchCount(data)
		var gate map[string]json.RawMessage
		if json.Unmarshal(data, &gate) != nil || string(gate["mode"]) != `"or"` ||
			string(gate["type"]) != `"logical"` || string(gate["outbound"]) != `"DR"` || gate["invert"] != nil {
			continue
		}
		action := string(gate["action"])
		if !slices.Contains([]string{"", `"route"`, `"bypass"`}, action) {
			continue
		}
		var children []json.RawMessage
		if json.Unmarshal(gate["rules"], &children) != nil {
			continue
		}
		kept := make([]json.RawMessage, 0, len(children))
		protocols := map[string]int{}
		private, policy, supported := false, false, true
		for _, child := range children {
			if protocol := portBranch(child); protocol != "" {
				protocols[protocol]++
				continue
			}
			var match map[string]json.RawMessage
			if json.Unmarshal(child, &match) != nil || len(match) != 1 {
				supported = false
			}
			switch {
			case string(match["ip_is_private"]) == "true":
				private = true
			case string(match["clash_mode"]) == `"direct"`:
				policy = true
			case string(match["rule_set"]) == `"geoip-cn"`:
			default:
				supported = false
			}
			kept = append(kept, child)
		}
		if !supported || !private || !policy || protocols["tcp"] != 1 || protocols["udp"] != 1 {
			continue
		}
		if target >= 0 {
			return nil, errors.New("configuration has multiple direct-rule gates")
		}
		target = i
		gate["rules"], _ = json.Marshal(kept)
		replacement, _ = json.Marshal(gate)
	}
	if target < 0 || total != 2 {
		return nil, errors.New("configuration does not support changing the port scope")
	}
	rules[target] = replacement
	route["rules"], _ = json.Marshal(rules)
	top["route"], _ = json.Marshal(route)
	return json.MarshalIndent(top, "", "  ")
}

func portBranchCount(raw json.RawMessage) int {
	if portBranch(raw) != "" {
		return 1
	}
	var node struct{ Rules []json.RawMessage }
	if json.Unmarshal(raw, &node) != nil {
		return 0
	}
	total := 0
	for _, child := range node.Rules {
		total += portBranchCount(child)
	}
	return total
}

func portBranch(raw json.RawMessage) string {
	var node map[string]json.RawMessage
	if json.Unmarshal(raw, &node) != nil || len(node) != 3 || string(node["type"]) != `"logical"` || string(node["mode"]) != `"and"` {
		return ""
	}
	var rules []map[string]json.RawMessage
	if json.Unmarshal(node["rules"], &rules) != nil || len(rules) != 2 || len(rules[0]) != 1 ||
		len(rules[1]) != 2 || string(rules[1]["invert"]) != "true" {
		return ""
	}
	var network string
	var ports []uint16
	if json.Unmarshal(rules[0]["network"], &network) != nil || (network != "tcp" && network != "udp") ||
		json.Unmarshal(rules[1]["port"], &ports) != nil || len(ports) == 0 || slices.Contains(ports, 0) {
		return ""
	}
	return network
}
