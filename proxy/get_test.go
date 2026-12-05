package proxies

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/beck-8/subs-check/config"
)

const vmessLink = "vmess://eyJ2IjoiMiIsInBzIjoi5rWL6K+V6IqC54K5IiwiYWRkIjoiMS4xLjEuMSIsInBvcnQiOiI0NDMiLCJpZCI6ImI4MzEzODFkLTYzMjQtNGQ1My1hZDRmLThjZGE0OGIzMDgxMSIsImFpZCI6IjAiLCJuZXQiOiJ3cyIsInR5cGUiOiJub25lIiwiaG9zdCI6IiIsInBhdGgiOiIvIiwidGxzIjoidGxzIn0="

const clashYaml = `proxies:
  - name: h2
    type: hysteria2
    server: 2.2.2.2
    port: 443
    password: pass
    obfs_password: obfs
  - name: vm
    type: vmess
    server: 3.3.3.3
    port: 443
    uuid: b831381d-6324-4d53-ad4f-8cda48b30811
`

func withTestConfig(t *testing.T, mutate func(*config.Config)) {
	t.Helper()
	old := config.GlobalConfig
	cfg := *old
	mutate(&cfg)
	config.GlobalConfig = &cfg
	t.Cleanup(func() { config.GlobalConfig = old })
}

func encode(s string, raw bool) string {
	if raw {
		return base64.RawStdEncoding.EncodeToString([]byte(s))
	}
	return base64.StdEncoding.EncodeToString([]byte(s))
}

func TestParseSubUrlList(t *testing.T) {
	lines := "https://example.com/sub-a\nhttps://example.com/sub-b#tag\n# comment\n\n"

	tests := []struct {
		name string
		body string
		want []string
	}{
		{"plain lines", lines, []string{"https://example.com/sub-a", "https://example.com/sub-b#tag"}},
		{"base64 lines", encode("https://example.com/sub-a\nhttps://example.com/sub-b\n", false), []string{"https://example.com/sub-a", "https://example.com/sub-b"}},
		{"base64 raw lines", encode("https://example.com/sub-a\n", true), []string{"https://example.com/sub-a"}},
		{"yaml array", "- https://example.com/sub-a\n- https://example.com/sub-b\n", []string{"https://example.com/sub-a", "https://example.com/sub-b"}},
		{"json array", `["https://example.com/sub-a","https://example.com/sub-b"]`, []string{"https://example.com/sub-a", "https://example.com/sub-b"}},
		{"proxy links", vmessLink + "\nss://YWVzLTEyOC1nY206cGFzc3dvcmQ@1.1.1.1:8388#a\n", nil},
		{"base64 proxy links", encode(vmessLink+"\n", false), nil},
		{"clash yaml", clashYaml, nil},
		{"mixed junk", "这是你的订阅：\nhttps://example.com/sub-a\n", nil},
		{"empty", "", nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseSubUrlList([]byte(tt.body))
			if len(got) != len(tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("got %v, want %v", got, tt.want)
				}
			}
		})
	}
}

func TestParseSubProxies(t *testing.T) {
	proxies, err := parseSubProxies([]byte(clashYaml))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(proxies) != 2 {
		t.Fatalf("got %d proxies, want 2", len(proxies))
	}
	if _, ok := proxies[0]["obfs_password"]; ok {
		t.Error("obfs_password should be renamed to obfs-password")
	}
	if proxies[0]["obfs-password"] != "obfs" {
		t.Errorf("got obfs-password %v, want obfs", proxies[0]["obfs-password"])
	}

	proxies, err = parseSubProxies([]byte(encode(vmessLink, false)))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(proxies) != 1 || proxies[0]["type"] != "vmess" {
		t.Fatalf("unexpected proxies: %v", proxies)
	}

	if _, err := parseSubProxies([]byte("port: 7890\n")); err == nil {
		t.Fatal("expected error for yaml without proxies")
	}
}

// nestedServer 起一个聚合订阅 + 两个子订阅的测试服务
func nestedServer(t *testing.T, aggregate func(base string) string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	mux.HandleFunc("/sub-a", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, encode(vmessLink, false))
	})
	mux.HandleFunc("/sub-b", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "proxies:\n  - name: son\n    type: vmess\n    server: 3.3.3.3\n    port: 443\n    uuid: b831381d-6324-4d53-ad4f-8cda48b30811\n")
	})
	mux.HandleFunc("/agg", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, aggregate(srv.URL))
	})
	return srv
}

func TestGetProxiesNested(t *testing.T) {
	srv := nestedServer(t, func(base string) string {
		return fmt.Sprintf("%s/sub-a\n%s/sub-b\n", base, base)
	})

	withTestConfig(t, func(c *config.Config) {
		c.SubUrlsReTry = 1
		c.SubUrlsTimeout = 5
		c.NodeType = nil
		c.SubUrlsRemote = nil
		c.SubUrls = []string{srv.URL + "/agg"}
		c.DNS.Enable = false
	})

	proxies, err := GetProxies()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(proxies) != 2 {
		t.Fatalf("got %d proxies, want 2", len(proxies))
	}
}

func TestCollectSubProxiesNested(t *testing.T) {
	withTestConfig(t, func(c *config.Config) {
		c.SubUrlsReTry = 1
		c.SubUrlsTimeout = 5
		c.NodeType = nil
		c.DNS.Enable = false
	})

	srv := nestedServer(t, func(base string) string {
		return fmt.Sprintf("%s/sub-a\n%s/sub-b#child\n", base, base)
	})

	got := collectSubProxies(subEntry{url: srv.URL + "/agg", source: "test"}, "", 0, map[string]struct{}{})
	if len(got) != 2 {
		t.Fatalf("got %d proxies, want 2", len(got))
	}
	if got[0]["sub_url"] != srv.URL+"/sub-a" || got[1]["sub_url"] != srv.URL+"/sub-b#child" {
		t.Fatalf("nested proxies should keep their own sub_url: %v", got)
	}
	if _, ok := got[0]["sub_tag"]; ok {
		t.Error("child without fragment should not get a sub_tag")
	}
	if got[1]["sub_tag"] != "child" {
		t.Errorf("got sub_tag %v, want child", got[1]["sub_tag"])
	}
}

func TestCollectSubProxiesNestedInheritsTag(t *testing.T) {
	withTestConfig(t, func(c *config.Config) {
		c.SubUrlsReTry = 1
		c.SubUrlsTimeout = 5
		c.NodeType = nil
		c.DNS.Enable = false
	})

	srv := nestedServer(t, func(base string) string {
		return fmt.Sprintf("%s/sub-a\n", base)
	})

	got := collectSubProxies(subEntry{url: srv.URL + "/agg#parent", source: "test"}, "", 0, map[string]struct{}{})
	if len(got) != 1 {
		t.Fatalf("got %d proxies, want 1", len(got))
	}
	if got[0]["sub_tag"] != "parent" {
		t.Errorf("got sub_tag %v, want parent", got[0]["sub_tag"])
	}
}

func TestCollectSubProxiesNestedCycle(t *testing.T) {
	withTestConfig(t, func(c *config.Config) {
		c.SubUrlsReTry = 1
		c.SubUrlsTimeout = 5
		c.NodeType = nil
		c.DNS.Enable = false
	})

	srv := nestedServer(t, func(base string) string {
		return fmt.Sprintf("%s/agg\n%s/agg\n", base, base)
	})

	got := collectSubProxies(subEntry{url: srv.URL + "/agg", source: "test"}, "", 0, map[string]struct{}{})
	if len(got) != 0 {
		t.Fatalf("got %d proxies, want 0", len(got))
	}
}

func TestCollectSubProxiesNodeTypeFilter(t *testing.T) {
	withTestConfig(t, func(c *config.Config) {
		c.SubUrlsReTry = 1
		c.SubUrlsTimeout = 5
		c.NodeType = []string{"ss"}
		c.DNS.Enable = false
	})

	srv := nestedServer(t, func(base string) string {
		return fmt.Sprintf("%s/sub-a\n%s/sub-b\n", base, base)
	})

	got := collectSubProxies(subEntry{url: srv.URL + "/agg", source: "test"}, "", 0, map[string]struct{}{})
	if len(got) != 0 {
		t.Fatalf("got %d proxies, want 0 after NodeType filter", len(got))
	}
}
