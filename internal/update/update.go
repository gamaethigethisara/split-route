// Package update finds new Split Route builds on GitHub and installs them.
//
// Every push to main builds a pre-release tagged build-N with SplitRoute.exe.
// The app compares N with its own build number, downloads the exe, checks
// its SHA-256 against the one GitHub reports, swaps it with the running exe
// (Windows lets a running exe be renamed) and restarts.
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	repo      = "gamaethigethisara/split-route"
	assetName = "SplitRoute.exe"
)

// Info describes the newest build on GitHub.
type Info struct {
	Current   int       `json:"current"`   // this app's build number (0 = unknown)
	Latest    int       `json:"latest"`    // newest build on GitHub
	Available bool      `json:"available"` // Latest is newer than Current
	Notes     string    `json:"notes"`
	Published time.Time `json:"published"`
	Checked   time.Time `json:"checked"`
	Error     string    `json:"error"`

	url    string
	size   int64
	digest string
}

type release struct {
	TagName   string    `json:"tag_name"`
	Body      string    `json:"body"`
	Draft     bool      `json:"draft"`
	Published time.Time `json:"published_at"`
	Assets    []struct {
		Name   string `json:"name"`
		URL    string `json:"browser_download_url"`
		Size   int64  `json:"size"`
		Digest string `json:"digest"` // "sha256:<hex>"
	} `json:"assets"`
}

// BuildOf reads N from a "build-N" tag.
func BuildOf(tag string) int {
	n, err := strconv.Atoi(strings.TrimPrefix(tag, "build-"))
	if err != nil || !strings.HasPrefix(tag, "build-") {
		return 0
	}
	return n
}

var client = &http.Client{Timeout: 30 * time.Second}

// Check asks GitHub for the newest build.
func Check(ctx context.Context, current int) (Info, error) {
	info := Info{Current: current, Checked: time.Now()}
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://api.github.com/repos/"+repo+"/releases?per_page=10", nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "SplitRoute-updater")
	resp, err := client.Do(req)
	if err != nil {
		return info, errors.New("could not reach GitHub")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return info, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	var rels []release
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&rels); err != nil {
		return info, errors.New("could not read GitHub's answer")
	}
	pickLatest(&info, rels)
	return info, nil
}

func pickLatest(info *Info, rels []release) {
	for _, r := range rels {
		n := BuildOf(r.TagName)
		if r.Draft || n <= info.Latest {
			continue
		}
		for _, a := range r.Assets {
			if a.Name == assetName && a.Size > 1<<20 {
				info.Latest, info.Notes, info.Published = n, r.Body, r.Published
				info.url, info.size, info.digest = a.URL, a.Size, a.Digest
			}
		}
	}
	info.Available = info.Current > 0 && info.Latest > info.Current
}

// Download fetches the new exe into dir and verifies it. progress gets the
// share done, 0..1.
func Download(ctx context.Context, info Info, dir string, progress func(float64)) (string, error) {
	if info.url == "" {
		return "", errors.New("no update to download")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", info.url, nil)
	req.Header.Set("User-Agent", "SplitRoute-updater")
	dl := &http.Client{} // no overall timeout: slow links are fine
	resp, err := dl.Do(req)
	if err != nil {
		return "", errors.New("download failed: could not reach GitHub")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("download failed: %s", resp.Status)
	}
	path := dir + string(os.PathSeparator) + fmt.Sprintf("SplitRoute-build-%d.exe", info.Latest)
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	var done int64
	buf := make([]byte, 64*1024)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				f.Close()
				os.Remove(path)
				return "", werr
			}
			h.Write(buf[:n])
			done += int64(n)
			if progress != nil && info.size > 0 {
				progress(float64(done) / float64(info.size))
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			os.Remove(path)
			return "", errors.New("download was interrupted, please try again")
		}
	}
	f.Close()
	if done != info.size {
		os.Remove(path)
		return "", errors.New("download was incomplete, please try again")
	}
	if want, ok := strings.CutPrefix(info.digest, "sha256:"); ok {
		if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, want) {
			os.Remove(path)
			return "", errors.New("the downloaded file did not match GitHub's checksum")
		}
	}
	return path, nil
}
