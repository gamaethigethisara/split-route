package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestPickLatest(t *testing.T) {
	var rels []release
	mk := func(tag string, size int64, draft bool) release {
		r := release{TagName: tag, Draft: draft}
		r.Assets = append(r.Assets, struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			Size   int64  `json:"size"`
			Digest string `json:"digest"`
		}{Name: assetName, URL: "u" + tag, Size: size})
		return r
	}
	rels = append(rels, mk("build-7", 2<<20, true), mk("build-6", 2<<20, false), mk("build-5", 2<<20, false), mk("v1", 2<<20, false), mk("build-9", 10, false))
	info := Info{Current: 5}
	pickLatest(&info, rels)
	if info.Latest != 6 || !info.Available || info.url != "ubuild-6" {
		t.Fatalf("%+v", info)
	}
	info = Info{Current: 6}
	pickLatest(&info, rels)
	if info.Available {
		t.Fatal("same build offered")
	}
	info = Info{Current: 0}
	pickLatest(&info, rels)
	if info.Available {
		t.Fatal("unknown build should not be offered automatically")
	}
}

func TestDownloadVerifies(t *testing.T) {
	data := make([]byte, 3<<20)
	for i := range data {
		data[i] = byte(i)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(data) }))
	defer srv.Close()
	sum := sha256.Sum256(data)
	dir := t.TempDir()

	info := Info{Latest: 6, url: srv.URL, size: int64(len(data)), digest: "sha256:" + hex.EncodeToString(sum[:])}
	p, err := Download(context.Background(), info, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(p); st.Size() != int64(len(data)) {
		t.Fatal("size")
	}
	info.digest = "sha256:00"
	if _, err := Download(context.Background(), info, dir, nil); err == nil {
		t.Fatal("bad checksum accepted")
	}
	info.digest, info.size = "", 5
	if _, err := Download(context.Background(), info, dir, nil); err == nil {
		t.Fatal("wrong size accepted")
	}
}
