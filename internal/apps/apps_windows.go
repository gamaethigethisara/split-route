//go:build windows

package apps

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

type regRoot struct {
	root registry.Key
	path string
}

var uninstallRoots = []regRoot{
	{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`},
	{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`},
	{registry.CURRENT_USER, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`},
}

var appPathRoots = []regRoot{
	{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths`},
	{registry.CURRENT_USER, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths`},
}

// List returns installed and running programs, sorted by name.
func List() ([]App, error) {
	winDir := strings.ToLower(os.Getenv("SystemRoot"))
	if winDir == "" {
		winDir = `c:\windows`
	}
	byKey := map[string]*App{}

	add := func(exe, name, publisher string, installed, running bool) {
		if exe == "" || !strings.EqualFold(filepath.Ext(exe), ".exe") || skipName(exe) {
			return
		}
		k := Key(exe)
		a, ok := byKey[k]
		if !ok {
			if st, err := os.Stat(exe); err != nil || st.IsDir() {
				return
			}
			a = &App{Key: k, Exe: exe, System: strings.HasPrefix(k, winDir+`\`)}
			byKey[k] = a
		}
		if name != "" && (a.Name == "" || installed && !a.Installed) {
			a.Name = name
		}
		if publisher != "" {
			a.Publisher = publisher
		}
		a.Installed = a.Installed || installed
		a.Running = a.Running || running
	}

	for _, r := range uninstallRoots {
		readUninstall(r, add)
	}
	for _, r := range appPathRoots {
		readAppPaths(r, add)
	}
	for _, exe := range runningExes() {
		add(exe, "", "", false, true)
	}

	out := make([]App, 0, len(byKey))
	for _, a := range byKey {
		if a.Name == "" {
			a.Name = describe(a.Exe)
		}
		out = append(out, *a)
	}
	sortApps(out)
	return out, nil
}

func readUninstall(r regRoot, add func(exe, name, publisher string, installed, running bool)) {
	k, err := registry.OpenKey(r.root, r.path, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return
	}
	defer k.Close()
	subs, _ := k.ReadSubKeyNames(-1)
	for _, s := range subs {
		sk, err := registry.OpenKey(k, s, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		name, _, _ := sk.GetStringValue("DisplayName")
		icon, _, _ := sk.GetStringValue("DisplayIcon")
		pub, _, _ := sk.GetStringValue("Publisher")
		sysComp, _, _ := sk.GetIntegerValue("SystemComponent")
		_, _, parentErr := sk.GetStringValue("ParentKeyName")
		sk.Close()
		if name == "" || sysComp == 1 || parentErr == nil {
			continue
		}
		add(iconExe(icon), name, pub, true, false)
	}
}

func readAppPaths(r regRoot, add func(exe, name, publisher string, installed, running bool)) {
	k, err := registry.OpenKey(r.root, r.path, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return
	}
	defer k.Close()
	subs, _ := k.ReadSubKeyNames(-1)
	for _, s := range subs {
		sk, err := registry.OpenKey(k, s, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		p, _, _ := sk.GetStringValue("")
		sk.Close()
		add(cleanPath(p), "", "", true, false)
	}
}

// iconExe turns a DisplayIcon value such as `"C:\App\app.exe",0` into the path.
func iconExe(v string) string {
	v = strings.TrimSpace(v)
	if i := strings.LastIndex(v, ","); i > 0 {
		if _, err := strconv.Atoi(strings.TrimSpace(v[i+1:])); err == nil {
			v = v[:i]
		}
	}
	return cleanPath(v)
}

func cleanPath(v string) string {
	v = strings.Trim(strings.TrimSpace(v), `"`)
	if strings.Contains(v, "%") {
		if e, err := registry.ExpandString(v); err == nil {
			v = e
		}
	}
	return v
}

func runningExes() []string {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)

	var out []string
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		if pe.ProcessID == 0 || pe.ProcessID == 4 {
			continue
		}
		if p := processPath(pe.ProcessID); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ProcessPath returns the exe path of a running process ("" if not allowed).
func processPath(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

// describe returns the exe's FileDescription, or its file name.
func describe(exe string) string {
	base := strings.TrimSuffix(filepath.Base(exe), filepath.Ext(exe))
	var zero windows.Handle
	size, err := windows.GetFileVersionInfoSize(exe, &zero)
	if err != nil || size == 0 {
		return base
	}
	buf := make([]byte, size)
	if err := windows.GetFileVersionInfo(exe, 0, size, unsafe.Pointer(&buf[0])); err != nil {
		return base
	}
	var tr *[2]uint16
	var trLen uint32
	if err := windows.VerQueryValue(unsafe.Pointer(&buf[0]), `\VarFileInfo\Translation`, unsafe.Pointer(&tr), &trLen); err != nil || trLen < 4 {
		return base
	}
	var p *uint16
	var n uint32
	sub := fmt.Sprintf(`\StringFileInfo\%04x%04x\FileDescription`, tr[0], tr[1])
	if err := windows.VerQueryValue(unsafe.Pointer(&buf[0]), sub, unsafe.Pointer(&p), &n); err != nil || n == 0 {
		return base
	}
	if d := strings.TrimSpace(windows.UTF16PtrToString(p)); d != "" {
		return d
	}
	return base
}
