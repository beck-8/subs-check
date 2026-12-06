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
	nodeVersion     = "v24.23.0"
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
	platform string
	sha256   string
}

// Checksums are from https://nodejs.org/dist/v24.23.0/SHASUMS256.txt.
var distributions = []distribution{
	{"linux/amd64", "linux-x64", "87245483164e626bcc267117435d5642609c53df37a26cc51d9545cc9956b49a"},
	{"linux/arm64", "linux-arm64", "bf65da170e4379961830989f2ae8e56cc537797ff836568da955ea66a267a7fd"},
	{"darwin/amd64", "darwin-x64", "fea7684ed898b204119a840a8283e7062eb61c5a185c1965996d2ebfc36ef666"},
	{"darwin/arm64", "darwin-arm64", "fceeebf57c1f4f18aa6aa92114e60e3a55fa8a31210fffac52a2886b24a957c6"},
	{"windows/amd64", "win-x64", "1a86b01b32f129527aaf4226c334a8f75a0d318fd021c9f05112f3b8bac08c25"},
	{"windows/arm64", "win-arm64", "b0cb4f8d5abca68fcdca28271d3971b0619e7d395e44141b0171149b8d54e77d"},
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
			return fmt.Errorf("unsupported Node.js build target %q", target)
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
		filename:  "node_" + strings.Replace(dist.target, "/", "_", 1) + ".zst",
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
