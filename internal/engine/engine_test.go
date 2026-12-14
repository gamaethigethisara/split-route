package engine

import (
	"bufio"
	"crypto/tls"
	"io"
	"net"
	"testing"
	"time"
)

func clientHello(t *testing.T, server string) []byte {
	c, s := net.Pipe()
	go func() {
		tc := tls.Client(c, &tls.Config{ServerName: server, InsecureSkipVerify: true})
		tc.SetDeadline(time.Now().Add(time.Second))
		tc.Handshake()
	}()
	s.SetReadDeadline(time.Now().Add(time.Second))
	buf := make([]byte, 0, 4096)
	tmp := make([]byte, 4096)
	for {
		n, err := s.Read(tmp)
		buf = append(buf, tmp[:n]...)
		if err != nil || (len(buf) >= 5 && len(buf) >= 5+int(buf[3])<<8|int(buf[4])) {
			break
		}
	}
	s.Close()
	return buf
}

func TestSNI(t *testing.T) {
	b := clientHello(t, "rr3---sn-abc.googlevideo.com")
	name, need := sniFromClientHello(b)
	if name != "rr3---sn-abc.googlevideo.com" || need != 0 {
		t.Fatalf("got %q need %d", name, need)
	}
	if _, need := sniFromClientHello(b[:20]); need != len(b) {
		t.Fatalf("partial: need %d, want %d", need, len(b))
	}
	// through a bufio.Reader that receives the hello in two pieces
	c, s := net.Pipe()
	go func() { c.Write(b[:3]); time.Sleep(20 * time.Millisecond); c.Write(b[3:]) }()
	if h := sniffHost(bufio.NewReaderSize(s, 16384), 443); h != "rr3---sn-abc.googlevideo.com" {
		t.Fatalf("sniffHost: %q", h)
	}
}

func TestHTTPHost(t *testing.T) {
	c, s := net.Pipe()
	go func() { c.Write([]byte("GET / HTTP/1.1\r\nUser-Agent: x\r\nHost: Example.COM:8080\r\n\r\n")) }()
	if h := sniffHost(bufio.NewReaderSize(s, 16384), 80); h != "example.com" {
		t.Fatalf("got %q", h)
	}
}

func TestMatch(t *testing.T) {
	sites := []SiteRule{{Name: "YouTube", Domains: Presets[0].Domains, Adapter: "A"}}
	for h, ok := range map[string]bool{"www.youtube.com": true, "youtube.com": true, "rr1.googlevideo.com": true, "notyoutube.com": false, "": false} {
		if _, got := matchSite(h, sites); got != ok {
			t.Errorf("%q: %v", h, got)
		}
	}
	rules := []AppRule{{Key: `c:\program files (x86)\microsoft\edge\application\msedge.exe`, Adapter: "B"}}
	if _, ok := matchApp(`C:\Program Files (x86)\Microsoft\Edge\Application\159.0.1.2\msedge.exe`, rules); !ok {
		t.Error("edge version exe not matched")
	}
	if _, ok := matchApp(`C:\Program Files (x86)\Microsoft\Edge\Application\159.0.1.2\identity_helper.exe`, rules); !ok {
		t.Error("edge helper not matched")
	}
	if _, ok := matchApp(`C:\Program Files (x86)\Microsoft\EdgeWebView\Application\1.2\msedgewebview2.exe`, rules); ok {
		t.Error("webview matched")
	}
	sys := []AppRule{{Key: `c:\windows\system32\curl.exe`}}
	if _, ok := matchApp(`C:\Windows\System32\svchost.exe`, sys); ok {
		t.Error("system folder matched by prefix")
	}
}

func TestCleanDomain(t *testing.T) {
	for in, want := range map[string]string{"https://www.YouTube.com/watch?v=1": "youtube.com", "*.fbcdn.net": "fbcdn.net", "example.com:443": "example.com", "hello": "", "1.2.3.4": "", "bad domain.com": ""} {
		if got := CleanDomain(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}

func TestPrivate(t *testing.T) {
	if !private(net.ParseIP("192.168.8.1")) || private(net.ParseIP("142.250.1.1")) {
		t.Fatal("private()")
	}
}

func TestBucketRate(t *testing.T) {
	b := newBucket(kbpsToBytes(2000)) // 2 Mbps = 250000 B/s
	var n uint64
	w := &limitedWriter{w: io.Discard, n: &n, b: b}
	data := make([]byte, 125000) // half a second's worth
	start := time.Now()
	w.Write(data)
	w.Write(data)
	el := time.Since(start)
	// first burst is free, so ~0.75 s for 1 s of data
	if el < 600*time.Millisecond || el > 1300*time.Millisecond {
		t.Fatalf("took %v", el)
	}
	if n != 250000 {
		t.Fatalf("counted %d", n)
	}
	var l limits
	l.sync(map[string][2]int{"app:x": {2000, 0}})
	d, u := l.get("app:x")
	if d == nil || u == nil || d.rate != 250000 || u.rate != 0 {
		t.Fatal("limits.sync")
	}
	l.sync(nil)
	if d.rate != 0 {
		t.Fatal("removed limit still active")
	}
	if limitText(2000, 500) != "↓ 2 Mbps  ↑ 500 kbps" || limitText(1500, 0) != "↓ 1.5 Mbps" {
		t.Fatal(limitText(2000, 500), limitText(1500, 0))
	}
}
