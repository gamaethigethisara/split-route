//go:build windows

// Package system holds small Windows settings: start with Windows.
package system

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unicode/utf16"
)

const taskName = "Split Route"

func run(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return cmd.Run()
}

// Autostart says whether Split Route starts when the user signs in.
func Autostart() bool {
	return run("schtasks", "/Query", "/TN", taskName) == nil
}

// SetAutostart adds or removes the sign-in task. It runs with highest
// privileges, so Windows does not ask for permission at every start.
func SetAutostart(on bool) error {
	if !on {
		if !Autostart() {
			return nil
		}
		return run("schtasks", "/Delete", "/TN", taskName, "/F")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	// XML so the task also starts on battery and never times out.
	xml := `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo><Description>Starts Split Route when you sign in.</Description></RegistrationInfo>
  <Triggers><LogonTrigger><Enabled>true</Enabled><UserId>` + esc(os.Getenv("USERDOMAIN")+`\`+os.Getenv("USERNAME")) + `</UserId><Delay>PT5S</Delay></LogonTrigger></Triggers>
  <Principals><Principal id="Author"><LogonType>InteractiveToken</LogonType><RunLevel>HighestAvailable</RunLevel></Principal></Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <Enabled>true</Enabled>
  </Settings>
  <Actions Context="Author"><Exec><Command>` + esc(exe) + `</Command><Arguments>--minimized</Arguments></Exec></Actions>
</Task>`
	f, err := os.CreateTemp("", "splitroute-*.xml")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	// UTF-16LE with BOM, as schtasks expects.
	u := utf16.Encode([]rune(xml))
	b := make([]byte, 2+2*len(u))
	b[0], b[1] = 0xFF, 0xFE
	for i, c := range u {
		b[2+2*i], b[3+2*i] = byte(c), byte(c>>8)
	}
	f.Write(b)
	f.Close()
	return run("schtasks", "/Create", "/TN", taskName, "/XML", f.Name(), "/F")
}

func esc(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}
