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
	const bundle = "console.log('test Sub-Store bundle')"
	bundleAsset := subStoreAsset
	dir := t.TempDir()
	asset := filepath.Join(dir, bundleAsset.filename)
	transport := &testDownload{bodies: map[string]string{
		bundleAsset.releaseAPI: testReleaseResponse(bundleAsset.url, ""),
		bundleAsset.url:        "invalid bundle",
	}}
	client := &http.Client{Transport: transport}

	if err := prepare(client, dir, bundleAsset); err == nil || !strings.Contains(err.Error(), "no valid SHA-256") {
		t.Fatalf("expected invalid release digest error, got %v", err)
	}
	if transport.requests != 1 {
		t.Fatalf("download should require a valid release digest, got %d requests", transport.requests)
	}

	digest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(bundle)))
	transport.bodies[bundleAsset.releaseAPI] = testReleaseResponse(bundleAsset.url, digest)
	if err := prepare(client, dir, bundleAsset); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("expected checksum mismatch, got %v", err)
	}
	if _, err := os.Stat(asset); !os.IsNotExist(err) {
		t.Fatalf("unverified download should leave no asset, got %v", err)
	}

	transport.bodies[bundleAsset.url] = bundle
	if err := prepare(client, dir, bundleAsset); err != nil {
		t.Fatal(err)
	}
	if err := prepare(client, dir, bundleAsset); err != nil {
		t.Fatal(err)
	}
	if transport.requests != 5 {
		t.Fatalf("verified cache should avoid all requests, got %d requests", transport.requests)
	}

	if err := os.WriteFile(asset, []byte("damaged cache"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := prepare(client, dir, bundleAsset); err != nil {
		t.Fatal(err)
	}
	if transport.requests != 7 {
		t.Fatalf("expected to refresh release metadata and bundle after cache damage, got %d requests", transport.requests)
	}

	const nextBundle = "console.log('next Sub-Store bundle')"
	bundleAsset.url = strings.Replace(bundleAsset.url, subStoreVersion, "next-version", 1)
	bundleAsset.releaseAPI = strings.Replace(bundleAsset.releaseAPI, subStoreVersion, "next-version", 1)
	nextDigest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(nextBundle)))
	transport.bodies[bundleAsset.releaseAPI] = testReleaseResponse(bundleAsset.url, nextDigest)
	transport.bodies[bundleAsset.url] = nextBundle
	if err := prepare(client, dir, bundleAsset); err != nil {
		t.Fatal(err)
	}
	if transport.requests != 9 {
		t.Fatalf("expected to fetch the new release after the version changed, got %d requests", transport.requests)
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
	decoded, err := io.ReadAll(decoder)
	if err != nil || string(decoded) != nextBundle {
		t.Fatalf("updated asset = %q, err = %v", decoded, err)
	}
}

func testReleaseResponse(url, digest string) string {
	return fmt.Sprintf(`{"assets":[{"browser_download_url":%q,"digest":%q}]}`, url, digest)
}

type testDownload struct {
	bodies   map[string]string
	requests int
}

func (d *testDownload) RoundTrip(req *http.Request) (*http.Response, error) {
	d.requests++
	body, ok := d.bodies[req.URL.String()]
	if !ok {
		return nil, fmt.Errorf("unexpected request to %s", req.URL)
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
}
