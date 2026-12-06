package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

func TestPrepareVerifiesDownloadAndCache(t *testing.T) {
	const nodeBinary = "test Node.js binary"
	dist := distribution{
		target:   "windows/amd64",
		asset:    "windows_amd64",
		platform: "win-x64",
		sha256:   fmt.Sprintf("%x", sha256.Sum256([]byte(nodeBinary))),
	}
	dir := t.TempDir()
	asset := filepath.Join(dir, "node_windows_amd64.zst")
	transport := &testNodeDownload{body: "invalid binary"}
	client := &http.Client{Transport: transport}

	if err := prepare(client, dir, dist); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("expected checksum mismatch, got %v", err)
	}
	if _, err := os.Stat(asset); !os.IsNotExist(err) {
		t.Fatalf("unverified download should leave no asset, got %v", err)
	}

	transport.body = nodeBinary
	if err := prepare(client, dir, dist); err != nil {
		t.Fatal(err)
	}
	if err := prepare(client, dir, dist); err != nil {
		t.Fatal(err)
	}
	if transport.requests != 2 {
		t.Fatalf("verified cache should avoid another download, got %d requests", transport.requests)
	}

	if err := os.WriteFile(asset, []byte("damaged cache"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := prepare(client, dir, dist); err != nil {
		t.Fatal(err)
	}
	if transport.requests != 3 {
		t.Fatalf("expected to download again after cache damage, got %d requests", transport.requests)
	}
	file, err := os.Open(asset)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	decoder, err := zstd.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer decoder.Close()
	binary, err := io.ReadAll(decoder)
	if err != nil || string(binary) != nodeBinary {
		t.Fatalf("recovered asset = %q, err = %v", binary, err)
	}
}

type testNodeDownload struct {
	body     string
	requests int
}

func (d *testNodeDownload) RoundTrip(req *http.Request) (*http.Response, error) {
	d.requests++
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(d.body))}, nil
}
