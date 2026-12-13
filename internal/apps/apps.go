// Package apps lists the programs on the PC that the user can route:
// installed programs (registry) and programs running now.
package apps

import (
	"sort"
	"strings"
)

// App is one program, identified by its .exe path.
type App struct {
	Key       string `json:"key"`       // canonical lower-case exe path, used for rules
	Name      string `json:"name"`      // friendly name
	Exe       string `json:"exe"`       // full exe path
	Publisher string `json:"publisher"` // from the installer entry, if any
	Running   bool   `json:"running"`
	Installed bool   `json:"installed"` // has its own installer entry
	Windowed  bool   `json:"windowed"`  // has a visible window now
	System    bool   `json:"system"`    // lives under the Windows folder
	Helper    bool   `json:"helper"`    // background helper, hidden unless "Show all"
}

// Key gives the rule key for an exe path: lower case, backslashes, and a
// version folder such as "\159.0.4402.55\" removed, so that
// Edge\Application\159.0.4402.55\msedge.exe and Edge\Application\msedge.exe
// are the same program.
func Key(exe string) string {
	p := strings.ToLower(strings.TrimSpace(exe))
	p = strings.ReplaceAll(p, "/", `\`)
	for strings.Contains(p, `\\`) {
		p = strings.ReplaceAll(p, `\\`, `\`)
	}
	dir, base := splitPath(p)
	if d2, last := splitPath(dir); isVersion(last) {
		dir = d2
	}
	if dir == "" {
		return base
	}
	return dir + `\` + base
}

// Dir is the folder part of a key or path.
func Dir(p string) string {
	d, _ := splitPath(p)
	return d
}

// Base is the file part of a key or path.
func Base(p string) string {
	_, b := splitPath(p)
	return b
}

func splitPath(p string) (dir, base string) {
	i := strings.LastIndex(p, `\`)
	if i < 0 {
		return "", p
	}
	return p[:i], p[i+1:]
}

// isVersion says whether a folder name looks like "159.0.4402.55".
func isVersion(s string) bool {
	if s == "" || !strings.Contains(s, ".") {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && r != '.' {
			return false
		}
	}
	return true
}

// skipName hides programs that are never worth routing by themselves.
func skipName(exe string) bool {
	b := strings.ToLower(Base(strings.ReplaceAll(exe, "/", `\`)))
	for _, s := range []string{"unins", "uninstall", "setup", "update", "crashpad", "crashhandler", "elevation_service", "notification_helper"} {
		if strings.Contains(b, s) {
			return true
		}
	}
	return false
}

// markHelpers flags programs that are neither installed main programs nor
// showing a window: they stay hidden unless the user asks to see everything.
// A helper that lives inside an installed program's folder is routed with
// that program anyway.
func markHelpers(list []App) {
	for i := range list {
		a := &list[i]
		a.Helper = !a.Installed && !a.Windowed
	}
}

func sortApps(list []App) {
	sort.SliceStable(list, func(i, j int) bool {
		return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
	})
}
