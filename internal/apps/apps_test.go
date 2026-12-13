package apps

import "testing"

func TestKey(t *testing.T) {
	a := Key(`C:\Program Files (x86)\Microsoft\Edge\Application\159.0.4402.55\msedge.exe`)
	b := Key(`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`)
	if a != b || a != `c:\program files (x86)\microsoft\edge\application\msedge.exe` {
		t.Fatalf("keys differ: %q %q", a, b)
	}
	if Key(`C:\Tools\1.2\x.exe`) != `c:\tools\x.exe` {
		t.Fatal("version folder not removed")
	}
	if Key(`C:\Tools\v1\x.exe`) != `c:\tools\v1\x.exe` {
		t.Fatal("non-version folder removed")
	}
}
