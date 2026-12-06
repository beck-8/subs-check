// Command prepare-node downloads the Node.js binary embedded by the Go build.
package main

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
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

const nodeVersion = "v22.23.5"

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
	target := runtime.GOOS + "/" + runtime.GOARCH
	switch len(os.Args) {
	case 1:
	case 2:
		target = os.Args[1]
	default:
		log.Fatal("usage: prepare-node [GOOS/GOARCH|all]")
	}

	client := &http.Client{Timeout: 5 * time.Minute}
	matched := false
	for _, dist := range distributions {
		if target != "all" && target != dist.target {
			continue
		}
		matched = true
		if err := prepare(client, "assets", dist); err != nil {
			log.Fatalf("prepare Node.js %s for %s: %v", nodeVersion, dist.target, err)
		}
	}
	if !matched {
		goos, _, ok := strings.Cut(target, "/")
		if !ok {
			log.Fatalf("unsupported Node.js build target %q", target)
		}
		switch goos {
		case "linux", "darwin", "windows":
			if target != "linux/386" {
				log.Fatalf("unsupported Node.js build target %q", target)
			}
		}
		log.Printf("%s has no embedded Node.js", target)
	}
}

func prepare(client *http.Client, assetsDir string, dist distribution) error {
	output := filepath.Join(assetsDir, "node_"+dist.asset+".zst")
	checksumFile := output + ".sha256"
	if cached, err := os.ReadFile(checksumFile); err == nil {
		pin, digest, ok := strings.Cut(strings.TrimSpace(string(cached)), " ")
		if ok && pin == dist.sha256 {
			if actual, err := fileChecksum(output); err == nil && actual == digest {
				log.Printf("Using cached Node.js %s for %s", nodeVersion, dist.target)
				return nil
			}
		}
	}

	archiveName := "node-" + nodeVersion + "-" + dist.platform
	remotePath := archiveName + ".tar.gz"
	archiveMember := archiveName + "/bin/node"
	if strings.HasPrefix(dist.platform, "win-") {
		remotePath = dist.platform + "/node.exe"
		archiveMember = ""
	}
	url := "https://nodejs.org/dist/" + nodeVersion + "/" + remotePath
	log.Printf("Downloading Node.js %s for %s", nodeVersion, dist.target)

	workDir, err := os.MkdirTemp(assetsDir, ".prepare-node-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(workDir)

	downloadPath := filepath.Join(workDir, "download")
	if err := download(client, url, dist.sha256, downloadPath); err != nil {
		return err
	}

	stagedAsset := filepath.Join(workDir, "node.zst")
	digest, err := compressNode(downloadPath, archiveMember, stagedAsset)
	if err != nil {
		return err
	}
	stagedChecksum := filepath.Join(workDir, "node.zst.sha256")
	if err := os.WriteFile(stagedChecksum, []byte(dist.sha256+" "+digest+"\n"), 0644); err != nil {
		return err
	}
	if err := os.Rename(stagedAsset, output); err != nil {
		return err
	}
	return os.Rename(stagedChecksum, checksumFile)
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

func compressNode(downloadPath, archiveMember, output string) (string, error) {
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
				return "", fmt.Errorf("%s missing from Node.js archive", archiveMember)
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
