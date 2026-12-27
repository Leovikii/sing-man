package configuration

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

//go:embed templates/windows.json
var windowsTemplate []byte

//go:embed templates/linux.json
var linuxTemplate []byte

type fields = map[string]any

func object(v any) fields { m, _ := v.(fields); return m }
func str(v any) string    { s, _ := v.(string); return s }
func first(m fields, keys ...string) string {
	for _, key := range keys {
		if v := str(m[key]); v != "" {
			return v
		}
	}
	return ""
}
func enabled(v any) bool {
	switch v {
	case true, 1, "1", "true", "tls", "reality":
		return true
	}
	return false
}

func decode64(s string) []byte {
	s = strings.NewReplacer("-", "+", "_", "/", " ", "", "\t", "").Replace(strings.TrimRight(strings.TrimSpace(s), "="))
	b, err := base64.RawStdEncoding.DecodeString(s)
	if err != nil || len(b) > MaxSize || !utf8.Valid(b) {
		return nil
	}
	return b
}

var yamlList = regexp.MustCompile("(?m)^\\s*proxies\\s*:")

func nodeEntries(data []byte) ([]any, bool) {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || len(data) > MaxSize || !utf8.Valid(data) {
		return nil, false
	}
	var doc any
	switch {
	case data[0] == '{' || data[0] == '[':
		if json.Unmarshal(data, &doc) != nil {
			return nil, false
		}
		if list, ok := doc.([]any); ok {
			return list, true
		}
		if list, ok := object(doc)["outbounds"].([]any); ok {
			return list, true
		}
	case yamlList.Match(data):
		var input struct {
			Proxies []any `yaml:"proxies"`
		}
		if yaml.Unmarshal(data, &input) != nil {
			return nil, false
		}
		return input.Proxies, false
	default:
		if !bytes.Contains(data, []byte("://")) {
			data = decode64(string(data))
		}
		var list []any
		for line := range strings.SplitSeq(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line != "" && !strings.HasPrefix(line, "#") {
				list = append(list, line)
			}
		}
		return list, false
	}
	list, _ := object(doc)["proxies"].([]any)
	return list, false
}

func parseLink(link string) fields {
	scheme, body, ok := strings.Cut(link, "://")
	if !ok {
		return nil
	}
	token, _, _ := strings.Cut(body, "#")
	if scheme == "vmess" && !strings.Contains(token, "@") {
		var m fields
		if json.Unmarshal(decode64(token), &m) != nil || m == nil {
			return nil
		}
		m["type"], m["name"], m["server"], m["uuid"] = scheme, m["ps"], m["add"], m["id"]
		m["network"], m["cipher"], m["alterId"], m["serviceName"] = m["net"], m["scy"], m["aid"], m["path"]
		return m
	}
	if scheme == "ss" && !strings.Contains(token, "@") {
		encoded, _, _ := strings.Cut(token, "?")
		unescaped, _ := url.PathUnescape(encoded)
		decoded := string(decode64(unescaped))
		i := strings.LastIndexByte(decoded, '@')
		if i < 1 {
			return nil
		}
		link = "ss://" + url.User(decoded[:i]).String() + decoded[i:] + body[len(encoded):]
	}
	u, err := url.Parse(link)
	if err != nil || u.Hostname() == "" {
		return nil
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil
	}
	m := fields{}
	for key := range q {
		m[key] = q.Get(key)
	}
	user := u.User.Username()
	pass, hasPass := u.User.Password()
	port := u.Port()
	if port == "" {
		switch u.Scheme {
		case "http":
			port = "80"
		case "https", "hy2", "hysteria2":
			port = "443"
		}
	}
	m["type"], m["name"], m["server"], m["port"] = u.Scheme, u.Fragment, u.Hostname(), port
	if q.Get("type") != "" {
		m["network"] = q.Get("type")
	}
	m["tls"] = u.Scheme == "https" || enabled(m["tls"]) || enabled(m["security"])
	m["username"], m["password"], m["uuid"] = user, pass, user
	switch u.Scheme {
	case "ss":
		auth := user
		if hasPass {
			auth += ":" + pass
		} else if !strings.Contains(auth, ":") {
			auth = string(decode64(auth))
		}
		method, password, ok := strings.Cut(auth, ":")
		if !ok {
			return nil
		}
		m["cipher"], m["password"] = method, password
	case "trojan", "hy2", "hysteria2", "anytls":
		if hasPass {
			user += ":" + pass
		}
		m["password"] = user
	}
	return m
}

func proxyFields(p fields) fields {
	if p == nil || p["dialer-proxy"] != nil || p["detour"] != nil {
		return nil
	}
	kind := str(p["type"])
	switch kind {
	case "ss":
		kind = "shadowsocks"
	case "hy2":
		kind = "hysteria2"
	case "https":
		kind = "http"
	case "socks5":
		kind = "socks"
	}
	n := fields{"type": kind, "server": p["server"], "server_port": p["port"], "tag": p["name"], "uuid": p["uuid"], "password": p["password"], "username": p["username"]}
	reality := object(p["reality-opts"])
	key := first(p, "pbk")
	if key == "" {
		key = str(reality["public-key"])
	}
	if key == "" && (p["security"] == "reality" || reality != nil) {
		return nil
	}
	if enabled(p["tls"]) || p["type"] == "https" || key != "" || slices.Contains([]string{"trojan", "tuic", "hysteria2", "anytls"}, kind) {
		tls := fields{"enabled": true}
		if sni := first(p, "sni", "servername", "peer"); sni != "" {
			tls["server_name"] = sni
		}
		if enabled(p["allowInsecure"]) || enabled(p["skip-cert-verify"]) || enabled(p["insecure"]) {
			tls["insecure"] = true
		}
		if s := str(p["alpn"]); s != "" {
			tls["alpn"] = strings.Split(s, ",")
		} else if a, ok := p["alpn"].([]any); ok {
			tls["alpn"] = a
		}
		fp := first(p, "fp", "client-fingerprint")
		if key != "" {
			sid := str(p["sid"])
			if sid == "" {
				sid = str(reality["short-id"])
			}
			tls["reality"] = fields{"enabled": true, "public_key": key, "short_id": sid}
			if fp == "" {
				fp = "chrome"
			}
		}
		if fp != "" {
			tls["utls"] = fields{"enabled": true, "fingerprint": fp}
		}
		n["tls"] = tls
	}
	if kind == "vless" || kind == "vmess" || kind == "trojan" {
		network := str(p["network"])
		opts := object(p[network+"-opts"])
		switch network {
		case "", "tcp":
		case "grpc":
			name := str(p["serviceName"])
			if name == "" {
				name = str(opts["grpc-service-name"])
			}
			n["transport"] = fields{"type": "grpc", "service_name": name}
		case "ws", "http", "h2", "httpupgrade":
			if network == "h2" {
				network = "http"
			}
			path := str(opts["path"])
			if path == "" {
				path = str(p["path"])
			}
			t := fields{"type": network, "path": path}
			headers := object(opts["headers"])
			if headers != nil {
				t["headers"] = headers
			}
			host := opts["host"]
			if host == nil {
				host = p["host"]
			}
			if host != nil && host != "" {
				if network == "ws" {
					if headers == nil {
						headers = fields{}
					}
					headers["Host"] = host
					t["headers"] = headers
				} else {
					t["host"] = host
				}
			}
			n["transport"] = t
		default:
			return nil
		}
	}
	switch kind {
	case "vless":
		n["flow"] = p["flow"]
	case "vmess":
		security := first(p, "cipher", "encryption")
		if security == "" {
			security = "auto"
		}
		n["security"] = security
		if p["alterId"] != nil && p["alterId"] != "" {
			aid := p["alterId"]
			if text, ok := aid.(string); ok {
				value, err := strconv.ParseUint(text, 10, 32)
				if err != nil {
					return nil
				}
				aid = value
			}
			n["alter_id"] = aid
		}
	case "shadowsocks":
		n["method"] = p["cipher"]
		if plugin := str(p["plugin"]); plugin != "" {
			name, options, _ := strings.Cut(plugin, ";")
			if name == "obfs" {
				name = "obfs-local"
			}
			extra := []string{}
			for k, v := range object(p["plugin-opts"]) {
				if v == true {
					extra = append(extra, k)
				} else if v != false {
					extra = append(extra, fmt.Sprint(k, "=", v))
				}
			}
			slices.Sort(extra)
			if options != "" {
				extra = append([]string{options}, extra...)
			}
			n["plugin"], n["plugin_opts"] = name, strings.Join(extra, ";")
		}
	case "hysteria2":
		if obfs := str(p["obfs"]); obfs != "" && obfs != "none" {
			n["obfs"] = fields{"type": obfs, "password": p["obfs-password"]}
		}
	case "tuic":
		if value := first(p, "congestion_control", "congestion-controller"); value != "" {
			n["congestion_control"] = value
		}
	}
	return n
}

var nodeFields = map[string]string{
	"vless":       "uuid tls flow network packet_encoding multiplex transport",
	"vmess":       "uuid tls security alter_id global_padding authenticated_length network packet_encoding multiplex transport",
	"trojan":      "password tls network multiplex transport",
	"shadowsocks": "method password network multiplex udp_over_tcp plugin plugin_opts",
	"hysteria2":   "password tls network server_ports hop_interval hop_interval_max up_mbps down_mbps obfs",
	"tuic":        "uuid password tls network congestion_control udp_relay_mode udp_over_stream zero_rtt_handshake",
	"anytls":      "password tls",
	"socks":       "username password version network udp_over_tcp",
	"http":        "username password tls path headers",
}
var nestedFields = map[string]string{
	"tls": "enabled server_name disable_sni insecure alpn min_version max_version cipher_suites certificate certificate_public_key_sha256 client_certificate client_key ech utls reality",
	"ech": "enabled config", "utls": "enabled fingerprint", "reality": "enabled public_key short_id",
	"transport": "type path headers max_early_data early_data_header_name host method service_name",
	"multiplex": "enabled protocol padding max_connections min_streams max_streams brutal",
	"brutal":    "enabled up_mbps down_mbps", "obfs": "type password", "udp_over_tcp": "enabled version",
}

// Rebuild nested options as well: source paths and dialer dependencies must not survive conversion.
func projectFields(src fields, keys string) fields {
	dst := fields{}
	for _, key := range strings.Fields(keys) {
		value := src[key]
		if value == nil {
			continue
		}
		if nested := nestedFields[key]; nested != "" {
			if _, ok := value.(bool); ok && key == "udp_over_tcp" {
				dst[key] = value
				continue
			}
			m := object(value)
			if m == nil || m["certificate_path"] != nil || m["client_key_path"] != nil || m["client_certificate_path"] != nil || m["config_path"] != nil {
				return nil
			}
			child := projectFields(m, nested)
			if child == nil {
				return nil
			}
			dst[key] = child
		} else {
			if key == "headers" {
				if object(value) == nil {
					return nil
				}
				for _, v := range object(value) {
					if !stringList(v) {
						return nil
					}
				}
			} else if !validNodeValue(key, value) {
				return nil
			}
			dst[key] = value
		}
	}
	return dst
}
func stringList(v any) bool {
	switch a := v.(type) {
	case string, []string:
		return true
	case []any:
		for _, s := range a {
			if _, ok := s.(string); !ok {
				return false
			}
		}
		return true
	}
	return false
}
func validNodeValue(key string, v any) bool {
	switch key {
	case "enabled", "insecure", "disable_sni", "padding", "global_padding", "authenticated_length", "udp_over_stream", "zero_rtt_handshake":
		_, ok := v.(bool)
		return ok
	case "alpn", "certificate", "certificate_public_key_sha256", "client_certificate", "client_key", "cipher_suites", "config", "host", "server_ports":
		return stringList(v)
	case "max_connections", "min_streams", "max_streams", "max_early_data", "up_mbps", "down_mbps", "alter_id":
		switch n := v.(type) {
		case float64:
			return n >= 0 && n <= math.MaxUint32 && n == math.Trunc(n)
		case int:
			return n >= 0 && uint64(n) <= math.MaxUint32
		case int64:
			return n >= 0 && n <= math.MaxUint32
		case uint64:
			return n <= math.MaxUint32
		case json.Number:
			_, err := strconv.ParseUint(string(n), 10, 32)
			return err == nil
		default:
			return false
		}
	case "version":
		return slices.Contains([]string{"1", "2", "4", "4a", "5"}, fmt.Sprint(v))
	}
	_, ok := v.(string)
	return ok
}

var guid = regexp.MustCompile("(?i)^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$")
var serverName = regexp.MustCompile(`^[^\s/?#@\\]+$`)
var shortID = regexp.MustCompile("(?i)^([0-9a-f]{2}){0,8}$")

var allowedNodeValues = map[string]string{"plugin": "obfs-local v2ray-plugin", "security": "auto none zero aes-128-cfb aes-128-gcm chacha20-poly1305", "network": "tcp udp", "congestion_control": "cubic new_reno bbr", "udp_relay_mode": "native quic", "packet_encoding": "packetaddr xudp"}

func rebuildNode(src fields) fields {
	kind := str(src["type"])
	keys := nodeFields[kind]
	server := str(src["server"])
	if keys == "" || !serverName.MatchString(server) || src["detour"] != nil || src["realm"] != nil || src["dialer-proxy"] != nil {
		return nil
	}
	n := projectFields(src, keys)
	if n == nil {
		return nil
	}
	n["type"], n["server"] = kind, server
	if kind == "hysteria2" && n["server_ports"] != nil {
		ranges := []string{str(n["server_ports"])}
		if values, ok := n["server_ports"].([]any); ok {
			ranges = nil
			for _, value := range values {
				ranges = append(ranges, str(value))
			}
		}
		if len(ranges) == 0 {
			return nil
		}
		for _, span := range ranges {
			lo, hi, _ := strings.Cut(span, ":")
			a, _ := strconv.ParseUint(lo, 10, 16)
			b, err := strconv.ParseUint(hi, 10, 16)
			if a == 0 || err != nil || b < a {
				return nil
			}
		}
	} else {
		port, err := strconv.ParseUint(fmt.Sprint(src["server_port"]), 10, 16)
		if err != nil || port == 0 {
			return nil
		}
		n["server_port"] = port
	}
	if (kind == "vless" || kind == "vmess" || kind == "tuic") && !guid.MatchString(str(n["uuid"])) {
		return nil
	}
	tls := object(n["tls"])
	if slices.Contains([]string{"trojan", "hysteria2", "anytls", "tuic"}, kind) && tls["enabled"] != true {
		return nil
	}
	if slices.Contains([]string{"trojan", "hysteria2", "anytls", "shadowsocks"}, kind) && str(n["password"]) == "" {
		return nil
	}
	if r := object(tls["reality"]); r["enabled"] == true {
		b, err := base64.RawURLEncoding.DecodeString(str(r["public_key"]))
		if err != nil || len(b) != 32 || !shortID.MatchString(str(r["short_id"])) {
			return nil
		}
	}
	if t := object(n["transport"]); t != nil && !slices.Contains([]string{"ws", "grpc", "http", "httpupgrade", "quic"}, str(t["type"])) {
		return nil
	}
	if flow := str(n["flow"]); flow != "" && (flow != "xtls-rprx-vision" || tls["enabled"] != true || n["transport"] != nil || object(n["multiplex"])["enabled"] == true) {
		return nil
	}
	if kind == "shadowsocks" && !slices.Contains(strings.Fields("none aes-128-gcm aes-192-gcm aes-256-gcm chacha20-ietf-poly1305 xchacha20-ietf-poly1305 2022-blake3-aes-128-gcm 2022-blake3-aes-256-gcm 2022-blake3-chacha20-poly1305 aes-128-ctr aes-192-ctr aes-256-ctr aes-128-cfb aes-192-cfb aes-256-cfb rc4-md5 chacha20-ietf xchacha20"), str(n["method"])) {
		return nil
	}
	if o := object(n["obfs"]); o != nil && (o["type"] != "salamander" || str(o["password"]) == "") {
		return nil
	}
	for key, allowed := range allowedNodeValues {
		if v := str(n[key]); v != "" && !slices.Contains(strings.Fields(allowed), v) {
			return nil
		}
	}
	return n
}

func composeNodes(data []byte, desktop bool) ([]byte, int, int, error) {
	template := linuxTemplate
	if desktop {
		template = windowsTemplate
	}
	entries, native := nodeEntries(data)
	var nodes []fields
	used := map[string]int{"proxy": 1, "direct": 1, "bridge": 1, "GLOBAL": 1}
	var tags []string
	for _, entry := range entries {
		src := object(entry)
		if !native {
			if line, ok := entry.(string); ok {
				src = parseLink(line)
			}
			src = proxyFields(src)
		}
		node := rebuildNode(src)
		if node == nil {
			continue
		}
		name := strings.TrimSpace(str(src["tag"]))
		if name == "" {
			name = str(node["server"])
		}
		tag := name
		for used[tag] > 0 {
			used[name]++
			tag = name + " (" + strconv.Itoa(used[name]) + ")"
		}
		used[tag] = 1
		node["tag"] = tag
		tags = append(tags, tag)
		nodes = append(nodes, node)
	}
	if len(tags) == 0 {
		return nil, 0, len(entries), Problem{Code: "noNodes", Detail: "subscription contains no usable nodes"}
	}
	// Preserve every byte outside the selector and the end of the outbound list.
	selector := []byte(`"outbounds": []`)
	end := []byte("\n  ],\n  \"route\": {")
	if bytes.Count(template, selector) != 1 || bytes.Count(template, end) != 1 {
		return nil, 0, 0, errors.New("ambiguous node template")
	}
	before, rest, _ := bytes.Cut(template, selector)
	between, after, ok := bytes.Cut(rest, end)
	if !ok {
		return nil, 0, 0, errors.New("invalid node template")
	}
	names, err := json.MarshalIndent(tags, "      ", "  ")
	if err != nil {
		return nil, 0, 0, err
	}
	var result bytes.Buffer
	result.Write(before)
	result.WriteString(`"outbounds": `)
	result.Write(names)
	result.Write(between)
	for _, node := range nodes {
		item, err := json.MarshalIndent(node, "    ", "  ")
		if err != nil {
			return nil, 0, 0, err
		}
		result.WriteString(",\n    ")
		result.Write(item)
	}
	result.Write(end)
	result.Write(after)
	raw := result.Bytes()
	if len(raw) > MaxSize {
		return nil, 0, len(entries), errors.New("generated configuration is too large")
	}
	if !json.Valid(raw) {
		return nil, 0, 0, errors.New("invalid generated configuration")
	}
	return raw, len(tags), len(entries) - len(tags), nil
}
