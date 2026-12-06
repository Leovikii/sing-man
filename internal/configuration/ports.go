package configuration

import (
	"encoding/json"
	"errors"
	"slices"
)

// WithoutPortLimits removes only the supported direct and desktop bridge port gates.
func WithoutPortLimits(raw []byte, desktop bool) ([]byte, error) {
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
	direct, bridge := false, false
	for _, outbound := range config.Outbounds {
		bridge = bridge || outbound.Type == "bridge" && outbound.Tag == "BR"
		direct = direct || outbound.Type == "direct" && outbound.Tag == "DR"
	}
	if bridge && !desktop {
		return nil, errors.New("configuration is not a Linux port template")
	}
	var top map[string]json.RawMessage
	var route map[string]json.RawMessage
	var rules []json.RawMessage
	if !direct || json.Unmarshal(raw, &top) != nil || json.Unmarshal(config.Rules, &route) != nil ||
		json.Unmarshal(route["rules"], &rules) != nil {
		return nil, errors.New("configuration has no supported direct-rule gate")
	}
	directGate, bridgeGate, total := false, false, 0
	for i, data := range rules {
		total += portBranchCount(data, 0)
		var gate map[string]json.RawMessage
		if json.Unmarshal(data, &gate) != nil {
			continue
		}
		action := jsonString(gate["action"])
		route := gate["action"] == nil || action == "route"
		outbound := jsonString(gate["outbound"])
		switch {
		case outbound == "DR" && (route || action == "bypass"):
			if stripPortGate(gate) {
				if directGate {
					return nil, errors.New("configuration has multiple direct-rule gates")
				}
				directGate = true
				rules[i], _ = json.Marshal(gate)
			}
		case bridge && outbound == "BR" && jsonString(gate["mode"]) == "and" &&
			jsonString(gate["type"]) == "logical" && gate["invert"] == nil && route:
			var children []map[string]json.RawMessage
			if bridgeGate || json.Unmarshal(gate["rules"], &children) != nil || len(children) != 2 ||
				len(children[0]) != 1 || jsonString(children[0]["preferred_by"]) != "BR" || !stripPortGate(children[1]) {
				return nil, errors.New("configuration has an unsupported bridge port gate")
			}
			bridgeGate = true
			gate["rules"], _ = json.Marshal(children)
			rules[i], _ = json.Marshal(gate)
		}
	}
	want := 2
	if bridge {
		want = 4
	}
	if !directGate || bridgeGate != bridge || total != want {
		return nil, errors.New("configuration does not support changing the port scope")
	}
	route["rules"], _ = json.Marshal(rules)
	top["route"], _ = json.Marshal(route)
	return json.MarshalIndent(top, "", "  ")
}

func stripPortGate(gate map[string]json.RawMessage) bool {
	var children []json.RawMessage
	if jsonString(gate["mode"]) != "or" || jsonString(gate["type"]) != "logical" || gate["invert"] != nil ||
		json.Unmarshal(gate["rules"], &children) != nil {
		return false
	}
	kept := make([]json.RawMessage, 0, len(children))
	protocols := map[string]int{}
	private, policy := false, false
	for _, child := range children {
		if protocol := portBranch(child); protocol != "" {
			protocols[protocol]++
			continue
		}
		var match map[string]json.RawMessage
		if json.Unmarshal(child, &match) != nil || len(match) != 1 {
			return false
		}
		switch {
		case string(match["ip_is_private"]) == "true":
			private = true
		case jsonString(match["clash_mode"]) == "direct":
			policy = true
		case jsonString(match["rule_set"]) == "geoip-cn":
		default:
			return false
		}
		kept = append(kept, child)
	}
	if !private || !policy || protocols["tcp"] != 1 || protocols["udp"] != 1 {
		return false
	}
	gate["rules"], _ = json.Marshal(kept)
	return true
}

func portBranchCount(raw json.RawMessage, depth int) int {
	if depth > 64 {
		// Port override only covers shallow, known templates. Reject deeper trees.
		return 5
	}
	if portBranch(raw) != "" {
		return 1
	}
	var node struct{ Rules []json.RawMessage }
	if json.Unmarshal(raw, &node) != nil {
		return 0
	}
	total := 0
	for _, child := range node.Rules {
		total += portBranchCount(child, depth+1)
		if total > 4 {
			break
		}
	}
	return total
}

func portBranch(raw json.RawMessage) string {
	var node map[string]json.RawMessage
	if json.Unmarshal(raw, &node) != nil || len(node) != 3 || jsonString(node["type"]) != "logical" || jsonString(node["mode"]) != "and" {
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
