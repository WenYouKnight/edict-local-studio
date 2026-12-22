package app

import (
	"encoding/json"
	"os"
	"path/filepath"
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

func switchSetup(installed bool, settingsPath, configPath string) string {
	if !installed {
		return "install"
	}
	data, err := os.ReadFile(settingsPath)
	var settings struct{ CurrentProviderCodex string }
	if err != nil || json.Unmarshal(data, &settings) != nil || strings.TrimSpace(settings.CurrentProviderCodex) == "" {
		return "configure"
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
	return switchSetup(switchInstalled(), filepath.Join(home, ".cc-switch", "settings.json"), filepath.Join(codexHome, "config.toml"))
}
