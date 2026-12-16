package configuration

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
)

// WithoutPortLimits removes only port bypass branches from direct and desktop bridge rules.
func WithoutPortLimits(raw []byte, desktop bool) ([]byte, error) {
	var config map[string]json.RawMessage
	if json.Unmarshal(raw, &config) != nil {
		return nil, errors.New("invalid route configuration")
	}
	if err := removePortLimits(config, desktop, false); err != nil {
		return nil, err
	}
	return json.MarshalIndent(config, "", "  ")
}

func removePortLimits(config map[string]json.RawMessage, desktop, probe bool) error {
	var route map[string]json.RawMessage
	var rules []json.RawMessage
	var outbounds []struct{ Type, Tag string }
	if json.Unmarshal(config["outbounds"], &outbounds) != nil ||
		json.Unmarshal(config["route"], &route) != nil ||
		route["rules"] == nil {
		return errors.New("invalid route configuration")
	}
	// Only logical branches can be removed. Escaped strings need full decoding.
	if probe && !bytes.Contains(route["rules"], []byte(`"logical"`)) && bytes.IndexByte(route["rules"], '\\') < 0 {
		return errors.New("configuration does not support changing the port scope")
	}
	if json.Unmarshal(route["rules"], &rules) != nil {
		return errors.New("invalid route configuration")
	}
	types := make(map[string]string, len(outbounds))
	for _, outbound := range outbounds {
		if outbound.Type == "bridge" && !desktop {
			return errors.New("configuration is not a Linux port template")
		}
		if outbound.Tag != "" {
			types[outbound.Tag] = outbound.Type
		}
	}
	changed := false
	kept := rules[:0]
	for _, raw := range rules {
		var rule map[string]json.RawMessage
		if json.Unmarshal(raw, &rule) == nil {
			kind := types[jsonString(rule["outbound"])]
			action := jsonString(rule["action"])
			if (kind == "direct" || kind == "bridge") &&
				(rule["action"] == nil || action == "route" || action == "bypass") {
				candidate, cut := prunePortBranches(raw, rule, 0)
				if cut {
					if probe {
						return nil
					}
					changed = true
					if candidate != nil {
						kept = append(kept, candidate)
					}
					continue
				}
			}
		}
		kept = append(kept, raw)
	}
	if !changed {
		return errors.New("configuration does not support changing the port scope")
	}
	route["rules"], _ = json.Marshal(kept)
	config["route"], _ = json.Marshal(route)
	return nil
}

// A removed bypass branch never matches. In an AND, that removes the entire
// parent branch. In an OR, the remaining alternatives can still match.
func prunePortBranches(raw json.RawMessage, rule map[string]json.RawMessage, depth int) (json.RawMessage, bool) {
	mode := jsonString(rule["mode"])
	if depth > 64 || jsonString(rule["type"]) != "logical" ||
		(rule["invert"] != nil && string(rule["invert"]) != "false") ||
		(mode != "and" && mode != "or") {
		return raw, false
	}
	for field := range rule {
		switch field {
		case "type", "mode", "rules", "invert":
		case "outbound", "action":
			if depth != 0 {
				return raw, false
			}
		default:
			return raw, false
		}
	}
	var children []json.RawMessage
	if json.Unmarshal(rule["rules"], &children) != nil {
		return raw, false
	}
	if mode == "and" && isPortGate(children) {
		return nil, true
	}
	changed := false
	kept := children[:0]
	for _, child := range children {
		var match map[string]json.RawMessage
		if json.Unmarshal(child, &match) == nil {
			next, cut := prunePortBranches(child, match, depth+1)
			changed = changed || cut
			if cut && next == nil && mode == "and" {
				return nil, true
			}
			child = next
		}
		if child != nil {
			kept = append(kept, child)
		}
	}
	if !changed {
		return raw, false
	}
	if len(kept) == 0 {
		return nil, true
	}
	if mode == "or" && len(kept) == 1 {
		if depth != 0 {
			return kept[0], true
		}
		var match map[string]json.RawMessage
		if json.Unmarshal(kept[0], &match) == nil && match != nil &&
			match["action"] == nil && match["outbound"] == nil {
			for _, field := range []string{"action", "outbound"} {
				if value := rule[field]; value != nil {
					match[field] = value
				}
			}
			next, _ := json.Marshal(match)
			return next, true
		}
	}
	rule["rules"], _ = json.Marshal(kept)
	next, _ := json.Marshal(rule)
	return next, true
}

func isPortGate(children []json.RawMessage) bool {
	if len(children) < 2 || len(children) > 3 {
		return false
	}
	network, ports, global := false, false, false
	for _, raw := range children {
		var match map[string]json.RawMessage
		if json.Unmarshal(raw, &match) != nil {
			return false
		}
		switch {
		case !network && len(match) == 1 && slices.Contains([]string{"tcp", "udp"}, jsonString(match["network"])):
			network = true
		case !global && len(match) == 2 && string(match["invert"]) == "true" && jsonString(match["clash_mode"]) == "global":
			global = true
		case !ports && len(match) == 2 && string(match["invert"]) == "true" && match["port"] != nil:
			var list []uint16
			if err := json.Unmarshal(match["port"], &list); err != nil {
				var port uint16
				if json.Unmarshal(match["port"], &port) != nil || port == 0 {
					return false
				}
			} else if len(list) == 0 || slices.Contains(list, 0) {
				return false
			}
			ports = true
		default:
			return false
		}
	}
	return network && ports
}
