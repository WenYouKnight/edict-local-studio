package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/sys/windows/registry"
)

func switchInstalled() bool {
	exists := func(dir string) bool {
		if !filepath.IsAbs(dir) {
			return false
		}
		info, err := os.Stat(filepath.Join(dir, "cc-switch.exe"))
		return err == nil && info.Mode().IsRegular()
	}
	for _, root := range []string{filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs"), os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")} {
		if exists(filepath.Join(root, "CC Switch")) {
			return true
		}
	}
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		for _, view := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
			k, err := registry.OpenKey(root, `Software\Microsoft\Windows\CurrentVersion\Uninstall`, registry.READ|view)
			if err != nil {
				continue
			}
			names, _ := k.ReadSubKeyNames(-1)
			for _, name := range names {
				entry, err := registry.OpenKey(k, name, registry.QUERY_VALUE|view)
				if err != nil {
					continue
				}
				label, _, _ := entry.GetStringValue("DisplayName")
				if strings.EqualFold(label, "CC Switch") {
					dir, _, _ := entry.GetStringValue("InstallLocation")
					if exists(dir) {
						entry.Close()
						k.Close()
						return true
					}
				}
				entry.Close()
			}
			k.Close()
		}
	}
	return false
}

type ccSwitchInfo struct {
	status   string
	tool     string
	provider string
	codex    bool
}

func providerValue(raw json.RawMessage) string {
	var value string
	if json.Unmarshal(raw, &value) == nil {
		return strings.TrimSpace(value)
	}
	var object map[string]any
	if json.Unmarshal(raw, &object) != nil {
		return ""
	}
	for _, key := range []string{"name", "id", "provider", "slug"} {
		if value, ok := object[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func readCurrentProvider(data []byte) (tool, provider string) {
	var settings map[string]json.RawMessage
	if json.Unmarshal(data, &settings) != nil {
		return "", ""
	}
	keys := make([]string, 0, len(settings))
	for key := range settings {
		if key == "currentProvider" || strings.HasPrefix(key, "currentProvider") {
			keys = append(keys, key)
		}
	}
	// CC Switch keeps one current provider per tool. The workbench's supported
	// execution adapter is Codex, so prefer its provider when both Codex and
	// Claude have independently selected providers.
	sort.SliceStable(keys, func(i, j int) bool {
		iCodex := strings.EqualFold(strings.TrimPrefix(keys[i], "currentProvider"), "Codex")
		jCodex := strings.EqualFold(strings.TrimPrefix(keys[j], "currentProvider"), "Codex")
		return iCodex && !jCodex
	})
	for _, key := range keys {
		value := providerValue(settings[key])
		if value == "" {
			continue
		}
		tool = strings.TrimPrefix(key, "currentProvider")
		if tool == "" {
			tool = "通用服务"
		}
		return tool, value
	}
	return "", ""
}

func switchSetup(installed bool, settingsPath, configPath string) string {
	if !installed {
		return "install"
	}
	data, err := os.ReadFile(settingsPath)
	tool, _ := readCurrentProvider(data)
	if err != nil || tool == "" {
		return "configure"
	}
	if !strings.EqualFold(tool, "Codex") {
		return "ready"
	}
	info, err := os.Stat(configPath)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return "configure"
	}
	return "ready"
}

func (s *Service) CCSwitchStatus() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "configure"
	}
	codexHome := os.Getenv("CODEX_HOME")
	if codexHome == "" {
		codexHome = filepath.Join(home, ".codex")
	}
	settingsPath := filepath.Join(home, ".cc-switch", "settings.json")
	configPath := filepath.Join(codexHome, "config.toml")
	if !switchInstalled() {
		return "install"
	}
	data, err := os.ReadFile(settingsPath)
	tool, provider := readCurrentProvider(data)
	if err != nil || tool == "" || provider == "" {
		return "configure"
	}
	if strings.EqualFold(tool, "Codex") {
		info, statErr := os.Stat(configPath)
		if statErr != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return "configure"
		}
	}
	return "ready|" + tool + "|" + provider
}

func (s *Service) ccSwitchInfo() ccSwitchInfo {
	status := s.CCSwitchStatus()
	if status == "install" || status == "configure" {
		return ccSwitchInfo{status: status}
	}
	parts := strings.SplitN(status, "|", 3)
	if len(parts) < 3 {
		return ccSwitchInfo{status: status, tool: "通用服务", codex: true}
	}
	return ccSwitchInfo{status: parts[0], tool: parts[1], provider: parts[2], codex: strings.EqualFold(parts[1], "Codex")}
}
