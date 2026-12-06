// Command prepare-assets downloads the Node.js and Sub-Store assets embedded by the Go build.
package main

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"
)

const (
	nodeVersion     = "v22.23.5"
	subStoreVersion = "2.44.41"
)

type buildAsset struct {
	filename   string
	label      string
	url        string
	sha256     string
	releaseAPI string
	tarMember  string
}

var subStoreAsset = buildAsset{
	filename:   "sub-store.bundle.js.zst",
	label:      "Sub-Store " + subStoreVersion,
	url:        "https://github.com/sub-store-org/Sub-Store/releases/download/" + subStoreVersion + "/sub-store.bundle.js",
	releaseAPI: "https://api.github.com/repos/sub-store-org/Sub-Store/releases/tags/" + subStoreVersion,
}

type distribution struct {
	target   string
	asset    string
	platform string
	sha256   string
}

// Checksums are from https://nodejs.org/dist/v22.23.5/SHASUMS256.txt.
var distributions = []distribution{
	{"linux/amd64", "linux_amd64", "linux-x64", "c54118104acc524633b5abe106bbf44a53126ec8b4e5fa105cb92b5d7de8a1a1"},
	{"linux/arm64", "linux_arm64", "linux-arm64", "8bd3dc69eee8f3f226315a80d7d1d4faccf217a4c8fae500168ac2e38f3bdba3"},
	{"linux/arm", "linux_armv7", "linux-armv7l", "02cd221808721481ba3edd8b51624a391b45357543b8144e6ff7aac35e1500ac"},
	{"darwin/amd64", "darwin_amd64", "darwin-x64", "c53383238206b9ae4db23c5d8a63645e2e753bec8ab51a49cc81939aa64e9422"},
	{"darwin/arm64", "darwin_arm64", "darwin-arm64", "e7131995759b61a0170b646010d2ad35a5d37b4cb0d471f3e8317eac6f742f3d"},
	{"windows/amd64", "windows_amd64", "win-x64", "247e9693d316da9857e44990e5e11709f596f18112251b8026ec6eed80bdf38a"},
	{"windows/arm64", "windows_arm64", "win-arm64", "c2eaa48231229b966bfef21554df203221862a9fc94ec2a6908aad5eaa6c0ba0"},
	{"windows/386", "windows_i386", "win-x86", "a6f12cfaa84f16d1cfb36ccca361e155acee9e8a4e47fdc3a684cda361ad245a"},
}

func main() {
	log.SetFlags(0)
	only := flag.String("only", "", "prepare only node or sub-store")
	flag.Parse()
	switch *only {
	case "", "node", "sub-store":
	default:
		log.Fatalf("unknown asset %q, expected node or sub-store", *only)
	}
	if flag.NArg() > 1 {
		log.Fatal("usage: prepare-assets [-only node|sub-store] [GOOS/GOARCH|all]")
	}
	target := runtime.GOOS + "/" + runtime.GOARCH
	if flag.NArg() == 1 {
		target = flag.Arg(0)
	}

	client := &http.Client{Timeout: 5 * time.Minute}
	if *only != "sub-store" {
		if err := prepareNodes(client, target); err != nil {
			log.Fatal(err)
		}
	}
	if *only != "node" {
		if err := prepare(client, "assets", subStoreAsset); err != nil {
			log.Fatalf("prepare %s: %v", subStoreAsset.label, err)
		}
	}
}

func prepareNodes(client *http.Client, target string) error {
	matched := false
	for _, dist := range distributions {
		if target != "all" && target != dist.target {
			continue
		}
		matched = true
		asset := dist.nodeAsset()
		if err := prepare(client, "assets", asset); err != nil {
			return fmt.Errorf("prepare %s: %w", asset.label, err)
		}
	}
	if !matched {
		goos, _, ok := strings.Cut(target, "/")
		if !ok {
			return fmt.Errorf("unsupported Node.js build target %q", target)
		}
		switch goos {
		case "linux", "darwin", "windows":
			if target != "linux/386" {
				return fmt.Errorf("unsupported Node.js build target %q", target)
			}
		}
		log.Printf("%s has no embedded Node.js", target)
	}
	return nil
}

func (dist distribution) nodeAsset() buildAsset {
	archiveName := "node-" + nodeVersion + "-" + dist.platform
	remotePath := archiveName + ".tar.gz"
	archiveMember := archiveName + "/bin/node"
	if strings.HasPrefix(dist.platform, "win-") {
		remotePath = dist.platform + "/node.exe"
		archiveMember = ""
	}
	return buildAsset{
		filename:  "node_" + dist.asset + ".zst",
		label:     "Node.js " + nodeVersion + " for " + dist.target,
		url:       "https://nodejs.org/dist/" + nodeVersion + "/" + remotePath,
		sha256:    dist.sha256,
		tarMember: archiveMember,
	}
}

func prepare(client *http.Client, assetsDir string, asset buildAsset) error {
	output := filepath.Join(assetsDir, asset.filename)
	checksumFile := output + ".sha256"
	cacheKey := asset.sha256
	if asset.releaseAPI != "" {
		cacheKey = asset.url
	}
	if cached, err := os.ReadFile(checksumFile); err == nil {
		key, digest, ok := strings.Cut(strings.TrimSpace(string(cached)), " ")
		if ok && key == cacheKey {
			if actual, err := fileChecksum(output); err == nil && actual == digest {
				log.Printf("Using cached %s", asset.label)
				return nil
			}
		}
	}

	log.Printf("Downloading %s", asset.label)

	expected := asset.sha256
	if asset.releaseAPI != "" {
		var err error
		expected, err = releaseChecksum(client, asset)
		if err != nil {
			return err
		}
	}

	workDir, err := os.MkdirTemp(assetsDir, ".prepare-assets-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(workDir)

	downloadPath := filepath.Join(workDir, "download")
	if err := download(client, asset.url, expected, downloadPath); err != nil {
		return err
	}

	stagedAsset := filepath.Join(workDir, asset.filename)
	digest, err := compressAsset(downloadPath, asset.tarMember, stagedAsset)
	if err != nil {
		return err
	}
	stagedChecksum := stagedAsset + ".sha256"
	if err := os.WriteFile(stagedChecksum, []byte(cacheKey+" "+digest+"\n"), 0644); err != nil {
		return err
	}
	if err := os.Rename(stagedAsset, output); err != nil {
		return err
	}
	return os.Rename(stagedChecksum, checksumFile)
}

func releaseChecksum(client *http.Client, asset buildAsset) (string, error) {
	resp, err := client.Get(asset.releaseAPI)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("read release %s: %s", asset.releaseAPI, resp.Status)
	}

	var release struct {
		Assets []struct {
			DownloadURL string `json:"browser_download_url"`
			Digest      string `json:"digest"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return "", fmt.Errorf("decode release %s: %w", asset.releaseAPI, err)
	}
	for _, file := range release.Assets {
		if file.DownloadURL != asset.url {
			continue
		}
		digest, ok := strings.CutPrefix(file.Digest, "sha256:")
		decoded, err := hex.DecodeString(digest)
		if !ok || err != nil || len(decoded) != sha256.Size {
			return "", fmt.Errorf("GitHub release has no valid SHA-256 for %s", asset.url)
		}
		return hex.EncodeToString(decoded), nil
	}
	return "", fmt.Errorf("asset %s not found in GitHub release", asset.url)
}

func download(client *http.Client, url, expected, output string) error {
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: %s", url, resp.Status)
	}

	file, err := os.Create(output)
	if err != nil {
		return err
	}
	hash := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(file, hash), resp.Body)
	closeErr := file.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if actual := fmt.Sprintf("%x", hash.Sum(nil)); actual != expected {
		return fmt.Errorf("SHA-256 mismatch for %s: got %s, want %s", url, actual, expected)
	}
	return nil
}

func compressAsset(downloadPath, archiveMember, output string) (string, error) {
	input, err := os.Open(downloadPath)
	if err != nil {
		return "", err
	}
	defer input.Close()

	var binary io.Reader = input
	if archiveMember != "" {
		gz, err := gzip.NewReader(input)
		if err != nil {
			return "", err
		}
		defer gz.Close()
		tarReader := tar.NewReader(gz)
		for {
			entry, err := tarReader.Next()
			if err == io.EOF {
				return "", fmt.Errorf("%s missing from download archive", archiveMember)
			}
			if err != nil {
				return "", err
			}
			if entry.Name == archiveMember && entry.Typeflag == tar.TypeReg && entry.Size > 0 {
				binary = tarReader
				break
			}
		}
	}

	file, err := os.Create(output)
	if err != nil {
		return "", err
	}
	defer file.Close()

	hash := sha256.New()
	encoder, err := zstd.NewWriter(io.MultiWriter(file, hash))
	if err != nil {
		return "", err
	}
	_, copyErr := io.Copy(encoder, binary)
	closeErr := encoder.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	if err := file.Close(); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

func fileChecksum(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}
