package engine

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"strings"
)

// sniFromClientHello returns the server name in a TLS ClientHello record, or
// "" if the bytes are not a ClientHello with SNI. need > 0 means more bytes
// are needed (the full record is that long).
func sniFromClientHello(b []byte) (name string, need int) {
	if len(b) < 5 {
		return "", 5
	}
	if b[0] != 0x16 || b[1] != 0x03 { // handshake, TLS 1.x
		return "", 0
	}
	recLen := int(binary.BigEndian.Uint16(b[3:5]))
	if len(b) < 5+recLen {
		return "", 5 + recLen
	}
	p := b[5 : 5+recLen]
	if len(p) < 4 || p[0] != 0x01 { // ClientHello
		return "", 0
	}
	p = p[4:]
	if len(p) < 34 {
		return "", 0
	}
	p = p[34:] // version + random
	skip := func(lenBytes int) bool {
		if len(p) < lenBytes {
			return false
		}
		n := 0
		for i := 0; i < lenBytes; i++ {
			n = n<<8 | int(p[i])
		}
		if len(p) < lenBytes+n {
			return false
		}
		p = p[lenBytes+n:]
		return true
	}
	if !skip(1) || !skip(2) || !skip(1) { // session id, cipher suites, compression
		return "", 0
	}
	if len(p) < 2 {
		return "", 0
	}
	extLen := int(binary.BigEndian.Uint16(p))
	p = p[2:]
	if len(p) > extLen {
		p = p[:extLen]
	}
	for len(p) >= 4 {
		typ := binary.BigEndian.Uint16(p)
		l := int(binary.BigEndian.Uint16(p[2:]))
		if len(p) < 4+l {
			return "", 0
		}
		data := p[4 : 4+l]
		p = p[4+l:]
		if typ != 0 { // server_name
			continue
		}
		if len(data) < 2 {
			return "", 0
		}
		list := data[2:]
		for len(list) >= 3 {
			nt := list[0]
			nl := int(binary.BigEndian.Uint16(list[1:]))
			if len(list) < 3+nl {
				return "", 0
			}
			if nt == 0 {
				return strings.ToLower(string(list[3 : 3+nl])), 0
			}
			list = list[3+nl:]
		}
		return "", 0
	}
	return "", 0
}

// hostFromHTTP returns the Host header of an HTTP request head.
func hostFromHTTP(b []byte) (host string, complete bool) {
	end := bytes.Index(b, []byte("\r\n\r\n"))
	head := b
	if end >= 0 {
		head = b[:end]
	}
	for _, line := range bytes.Split(head, []byte("\r\n"))[1:] {
		if len(line) > 5 && strings.EqualFold(string(line[:5]), "host:") {
			h := strings.TrimSpace(string(line[5:]))
			if i := strings.LastIndex(h, ":"); i > 0 && !strings.Contains(h[i:], "]") {
				h = h[:i]
			}
			return strings.ToLower(h), true
		}
	}
	return "", end >= 0
}

// sniffHost reads (without consuming) the first bytes a client sends and
// returns the site name, if it can find one.
func sniffHost(r *bufio.Reader, port uint16) string {
	if port == 443 {
		need := 5
		for tries := 0; tries < 4; tries++ {
			if need > r.Size() {
				need = r.Size()
			}
			b, err := r.Peek(need)
			name, more := sniFromClientHello(b)
			if name != "" || more == 0 || err != nil {
				return name
			}
			need = more
		}
		return ""
	}
	n := 1
	for n <= 8192 {
		b, err := r.Peek(n)
		if h, done := hostFromHTTP(b); h != "" || done || err != nil {
			return h
		}
		if r.Buffered() > n {
			n = r.Buffered()
		} else {
			n++
		}
	}
	return ""
}
