package proxies

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/beck-8/subs-check/config"
)

func boolPtr(v bool) *bool { return &v }

func TestGetProxies_PerSubPolicyAndUA(t *testing.T) {
	var mu sync.Mutex
	seenUA := make(map[string]string)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seenUA[r.URL.Path] = r.Header.Get("User-Agent")
		mu.Unlock()

		switch r.URL.Path {
		case "/paid":
			w.Write([]byte("proxies:\n  - {name: 'JP-01', type: trojan, server: 1.1.1.1, port: 443, password: p}\n"))
		case "/plain":
			w.Write([]byte("proxies:\n  - {name: 'US-01', type: trojan, server: 2.2.2.2, port: 443, password: p}\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	oldCfg := *config.GlobalConfig
	t.Cleanup(func() { *config.GlobalConfig = oldCfg })

	config.GlobalConfig.SubUrlsReTry = 1
	config.GlobalConfig.SubUrlsTimeout = 5
	config.GlobalConfig.SubUrlsConcurrent = 4
	config.GlobalConfig.SubUrlsGetUA = "GlobalUA/1.0"
	config.GlobalConfig.SubUrlsRemote = nil
	config.GlobalConfig.NodeType = nil
	config.GlobalConfig.DNS.Enable = false
	config.GlobalConfig.SubUrls = []config.SubURLItem{
		{
			URL: srv.URL + "/paid",
			Tag: "Moo",
			SubPolicy: config.SubPolicy{
				SpeedTest:  boolPtr(false),
				RenameNode: boolPtr(false),
				UA:         "PaidUA/2.0",
			},
		},
		{
			URL: srv.URL + "/plain#Free",
		},
	}

	got, err := GetProxies()
	if err != nil {
		t.Fatalf("GetProxies failed: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 proxies, got %d", len(got))
	}

	if seenUA["/paid"] != "PaidUA/2.0" {
		t.Errorf("/paid User-Agent = %q, want PaidUA/2.0", seenUA["/paid"])
	}
	if seenUA["/plain"] != "GlobalUA/1.0" {
		t.Errorf("/plain User-Agent = %q, want GlobalUA/1.0", seenUA["/plain"])
	}

	// First proxy carries tag "Moo" and policy overrides
	if got[0]["sub_tag"] != "Moo" {
		t.Errorf("got[0].sub_tag = %v, want Moo", got[0]["sub_tag"])
	}
	pol, ok := got[0]["sub_policy"].(*config.SubPolicy)
	if !ok || pol == nil {
		t.Fatalf("got[0].sub_policy missing or wrong type: %T", got[0]["sub_policy"])
	}
	if pol.EffectiveSpeedTestURL("https://global") != "" {
		t.Errorf("expected speed-test disabled on paid sub")
	}
	if pol.EffectiveRenameNode(true) {
		t.Errorf("expected rename-node disabled on paid sub")
	}

	// Second proxy carries fragment tag "Free" and no policy override
	if got[1]["sub_tag"] != "Free" {
		t.Errorf("got[1].sub_tag = %v, want Free", got[1]["sub_tag"])
	}
	if _, exists := got[1]["sub_policy"]; exists {
		t.Errorf("plain sub should not attach sub_policy")
	}
}
