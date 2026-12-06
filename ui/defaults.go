package ui

import _ "embed"

//go:embed preferences.defaults.json
var DefaultPreferences string

//go:embed management.zh-Hans.json
var ManagementChinese []byte

//go:embed appearance.colors.json
var AppearanceColors []byte
