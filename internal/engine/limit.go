package engine

import (
	"io"
	"sync"
	"sync/atomic"
	"time"
)

// bucket is a token bucket shared by every connection of one rule, so a
// limit applies to the program or website as a whole.
type bucket struct {
	mu     sync.Mutex
	rate   float64 // bytes per second; 0 = no limit
	tokens float64
	last   time.Time
}

const chunk = 16 * 1024

func newBucket(bytesPerSec float64) *bucket {
	return &bucket{rate: bytesPerSec, last: time.Now()}
}

func (b *bucket) setRate(bytesPerSec float64) {
	b.mu.Lock()
	b.rate = bytesPerSec
	b.mu.Unlock()
}

func (b *bucket) burst() float64 {
	// a quarter of a second, at least one chunk
	if x := b.rate / 4; x > chunk {
		return x
	}
	return chunk
}

// wait blocks until n bytes (n <= chunk) may be sent.
func (b *bucket) wait(n int) {
	if b == nil {
		return
	}
	for {
		b.mu.Lock()
		if b.rate <= 0 {
			b.mu.Unlock()
			return
		}
		now := time.Now()
		b.tokens += now.Sub(b.last).Seconds() * b.rate
		b.last = now
		if max := b.burst(); b.tokens > max {
			b.tokens = max
		}
		if b.tokens >= float64(n) {
			b.tokens -= float64(n)
			b.mu.Unlock()
			return
		}
		d := time.Duration((float64(n) - b.tokens) / b.rate * float64(time.Second))
		b.mu.Unlock()
		if d < 2*time.Millisecond {
			d = 2 * time.Millisecond
		}
		time.Sleep(d)
	}
}

// limitedWriter counts bytes and, with a bucket, holds them to its rate.
type limitedWriter struct {
	w io.Writer
	n *uint64
	b *bucket
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	total := 0
	for len(p) > 0 {
		c := len(p)
		if l.b != nil && c > chunk {
			c = chunk
		}
		l.b.wait(c)
		n, err := l.w.Write(p[:c])
		total += n
		atomic.AddUint64(l.n, uint64(n))
		if err != nil {
			return total, err
		}
		p = p[c:]
	}
	return total, nil
}

// kbpsToBytes turns kilobits per second into bytes per second.
func kbpsToBytes(kbps int) float64 {
	if kbps <= 0 {
		return 0
	}
	return float64(kbps) * 1000 / 8
}

// limits keeps one download and one upload bucket per rule.
type limits struct {
	mu sync.Mutex
	m  map[string][2]*bucket // rule id -> {down, up}
}

// sync makes the buckets match the rules: changed rates apply at once to
// connections already open.
func (l *limits) sync(want map[string][2]int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[string][2]*bucket{}
	}
	for id, bs := range l.m {
		if _, ok := want[id]; !ok {
			bs[0].setRate(0)
			bs[1].setRate(0)
			delete(l.m, id)
		}
	}
	for id, kb := range want {
		bs, ok := l.m[id]
		if !ok {
			bs = [2]*bucket{newBucket(0), newBucket(0)}
			l.m[id] = bs
		}
		bs[0].setRate(kbpsToBytes(kb[0]))
		bs[1].setRate(kbpsToBytes(kb[1]))
	}
}

func (l *limits) get(id string) (down, up *bucket) {
	l.mu.Lock()
	defer l.mu.Unlock()
	bs, ok := l.m[id]
	if !ok {
		return nil, nil
	}
	return bs[0], bs[1]
}

// limitText describes a limit for the Activity screen.
func limitText(downKbps, upKbps int) string {
	f := func(k int) string {
		if k%1000 == 0 {
			return itoa(uint16(k/1000)) + " Mbps"
		}
		if k >= 1000 {
			whole, frac := k/1000, (k%1000)/100
			return itoa(uint16(whole)) + "." + itoa(uint16(frac)) + " Mbps"
		}
		return itoa(uint16(k)) + " kbps"
	}
	s := ""
	if downKbps > 0 {
		s = "↓ " + f(downKbps)
	}
	if upKbps > 0 {
		if s != "" {
			s += "  "
		}
		s += "↑ " + f(upKbps)
	}
	return s
}

func itoa(p uint16) string {
	b := [5]byte{}
	i := len(b)
	for {
		i--
		b[i] = byte('0' + p%10)
		p /= 10
		if p == 0 {
			break
		}
	}
	return string(b[i:])
}
