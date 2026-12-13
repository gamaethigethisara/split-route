// Package apps lists the programs on the PC that the user can route:
// installed programs (registry) and programs running now.
package apps

import (
	"path/filepath"
	"sort"
	"strings"
)

// App is one program, identified by its .exe path.
type App struct {
	Key       string `json:"key"`       // lower-case exe path, used for rules
	Name      string `json:"name"`      // friendly name
	Exe       string `json:"exe"`       // full exe path
	Publisher string `json:"publisher"` // from the installer entry, if any
	Running   bool   `json:"running"`
	Installed bool   `json:"installed"`
	System    bool   `json:"system"` // lives under the Windows folder
}

// Key gives the rule key for an exe path.
func Key(exe string) string {
	return strings.ToLower(filepath.Clean(exe))
}

// skipName hides helpers that are never worth routing by themselves.
func skipName(exe string) bool {
	b := strings.ToLower(filepath.Base(exe))
	for _, s := range []string{"unins", "uninstall", "setup", "update", "crashpad", "crashhandler", "elevation_service", "notification_helper"} {
		if strings.Contains(b, s) {
			return true
		}
	}
	return false
}

func sortApps(list []App) {
	sort.SliceStable(list, func(i, j int) bool {
		return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
	})
}
