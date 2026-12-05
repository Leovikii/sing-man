package ui

import _ "embed"

//go:embed preferences.defaults.json
var DefaultPreferences string

//go:embed management.zh-Hans.json
var ManagementChinese []byte
