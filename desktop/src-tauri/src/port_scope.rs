use serde_json::Value;

fn port_branch(rule: &Value) -> Option<&str> {
    if rule["type"] != "logical" || rule["mode"] != "and" || rule.as_object()?.len() != 3 {
        return None;
    }
    let rules = rule["rules"].as_array()?;
    let [network, ports] = rules.as_slice() else {
        return None;
    };
    let protocol = network["network"].as_str()?;
    let values = ports["port"].as_array()?;
    (matches!(protocol, "tcp" | "udp")
        && network.as_object()?.len() == 1
        && ports.as_object()?.len() == 2
        && ports["invert"] == true
        && !values.is_empty()
        && values
            .iter()
            .all(|value| matches!(value.as_u64(), Some(1..=65535))))
    .then_some(protocol)
}

fn guarded_ports(rule: &Value) -> bool {
    if rule["type"] != "logical" || rule["mode"] != "or" || rule.get("invert").is_some() {
        return false;
    }
    let Some(rules) = rule["rules"].as_array() else {
        return false;
    };
    let protocols: Vec<_> = rules.iter().filter_map(port_branch).collect();
    matches!(protocols.as_slice(), ["tcp", "udp"] | ["udp", "tcp"])
        && rules.iter().all(|item| {
            port_branch(item).is_some()
                || item.as_object().is_some_and(|fields| fields.len() == 1)
                    && (item["ip_is_private"] == true
                        || item["clash_mode"] == "direct"
                        || item["rule_set"] == "geoip-cn")
        })
        && rules.iter().any(|rule| rule["ip_is_private"] == true)
        && rules.iter().any(|rule| rule["clash_mode"] == "direct")
}

fn total_port_branches(rules: &[Value]) -> usize {
    rules
        .iter()
        .map(|rule| {
            if port_branch(rule).is_some() {
                1
            } else {
                rule["rules"]
                    .as_array()
                    .map_or(0, |children| total_port_branches(children))
            }
        })
        .sum()
}

fn targets(config: &Value) -> Option<(usize, Option<usize>)> {
    let outbounds = config["outbounds"].as_array()?;
    if !outbounds
        .iter()
        .any(|item| item["tag"] == "DR" && item["type"] == "direct")
    {
        return None;
    }
    let bridge_exists = outbounds
        .iter()
        .any(|item| item["tag"] == "BR" && item["type"] == "bridge");
    let rules = config["route"]["rules"].as_array()?;
    let mut direct = None;
    let mut bridge = None;
    for (i, rule) in rules.iter().enumerate() {
        if rule["outbound"] == "DR"
            && guarded_ports(rule)
            && matches!(rule["action"].as_str(), None | Some("route" | "bypass"))
            && direct.replace(i).is_some()
        {
            return None;
        }
        if bridge_exists
            && rule["outbound"] == "BR"
            && rule["type"] == "logical"
            && rule["mode"] == "and"
            && rule.get("invert").is_none()
            && matches!(rule["action"].as_str(), None | Some("route"))
        {
            let [preferred, gate] = rule["rules"].as_array()?.as_slice() else {
                return None;
            };
            if preferred["preferred_by"] != "BR"
                || preferred.as_object()?.len() != 1
                || !guarded_ports(gate)
                || bridge.replace(i).is_some()
            {
                return None;
            }
        }
    }
    if bridge_exists != bridge.is_some()
        || total_port_branches(rules) != if bridge_exists { 4 } else { 2 }
    {
        return None;
    }
    Some((direct?, bridge))
}

pub(crate) fn supported(config: &Value) -> bool {
    targets(config).is_some()
}

pub(crate) fn remove_limits(config: &mut Value) -> bool {
    let Some((direct, bridge)) = targets(config) else {
        return false;
    };
    let rules = config["route"]["rules"].as_array_mut().unwrap();
    rules[direct]["rules"]
        .as_array_mut()
        .unwrap()
        .retain(|rule| port_branch(rule).is_none());
    if let Some(index) = bridge {
        rules[index]["rules"][1]["rules"]
            .as_array_mut()
            .unwrap()
            .retain(|rule| port_branch(rule).is_none());
    }
    true
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    fn gate() -> Value {
        json!({"type":"logical","mode":"or","rules":[
            {"type":"logical","mode":"and","rules":[{"network":"tcp"},{"invert":true,"port":[80,443]}]},
            {"type":"logical","mode":"and","rules":[{"network":"udp"},{"invert":true,"port":[443]}]},
            {"rule_set":"geoip-cn"},{"ip_is_private":true},{"clash_mode":"direct"}
        ]})
    }

    fn config(bridge: bool) -> Value {
        let mut direct = gate();
        direct["outbound"] = json!("DR");
        let mut config = json!({"outbounds":[{"type":"direct","tag":"DR"}],"route":{"rules":[
            {"port":53,"action":"hijack-dns"},direct,{"clash_mode":"global","outbound":"GLOBAL"}
        ]}});
        if bridge {
            config["outbounds"]
                .as_array_mut()
                .unwrap()
                .push(json!({"type":"bridge","tag":"BR"}));
            config["route"]["rules"].as_array_mut().unwrap().insert(1, json!({"type":"logical","mode":"and","outbound":"BR","rules":[{"preferred_by":"BR"},gate()]}));
        } else {
            config["route"]["rules"][1]["action"] = json!("bypass");
        }
        config
    }

    #[test]
    fn removes_both_windows_gates_and_keeps_unrelated_rules() {
        let mut value = config(true);
        assert!(remove_limits(&mut value));
        let rules = &value["route"]["rules"];
        assert_eq!(rules[0], json!({"port":53,"action":"hijack-dns"}));
        assert_eq!(rules[1]["rules"][0], json!({"preferred_by":"BR"}));
        assert_eq!(rules[1]["rules"][1]["rules"], rules[2]["rules"]);
        assert_eq!(
            rules[2]["rules"],
            json!([{"rule_set":"geoip-cn"},{"ip_is_private":true},{"clash_mode":"direct"}])
        );
        assert_eq!(rules[3]["clash_mode"], "global");
    }

    #[test]
    fn keeps_bypass_action_and_refuses_a_partial_or_unknown_shape() {
        let mut linux = config(false);
        assert!(remove_limits(&mut linux));
        assert_eq!(linux["route"]["rules"][1]["action"], "bypass");
        let mut incomplete = config(true);
        incomplete["route"]["rules"][1]["rules"][1] = json!({"ip_is_private":true});
        let original = incomplete.clone();
        assert!(!remove_limits(&mut incomplete));
        assert_eq!(incomplete, original);
        assert!(!supported(&json!({"route":{"rules":[{"port":53}]}})));
        let mut custom_gate = config(false);
        custom_gate["route"]["rules"][1]["rules"]
            .as_array_mut()
            .unwrap()
            .push(json!({"port_range":"1000:2000"}));
        assert!(!supported(&custom_gate));
    }
}
