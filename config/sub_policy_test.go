package config

import (
	"testing"

	"gopkg.in/yaml.v3"
)

func boolPtr(v bool) *bool { return &v }
func intPtr(v int) *int    { return &v }

func TestSubURLItem_UnmarshalMixed(t *testing.T) {
	raw := `
sub-urls:
  - "https://example.com/plain.yaml#Plain"
  - url: "https://example.com/paid.yaml"
    tag: "Paid"
    alive-check: true
    media-check: false
    speed-test: false
    rename-node: false
    min-speed: 2048
    download-mb: 5
    ua: "CustomUA/1.0"
  - url: "https://example.com/dl.yaml"
    speed-test-url: "https://speed.example.com/file"
`
	var cfg Config
	if err := yaml.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if len(cfg.SubUrls) != 3 {
		t.Fatalf("expected 3 sub-urls, got %d", len(cfg.SubUrls))
	}

	// 1. Plain string entry
	plain := cfg.SubUrls[0]
	if plain.URL != "https://example.com/plain.yaml#Plain" {
		t.Errorf("plain.URL = %q", plain.URL)
	}
	if plain.HasOverrides() {
		t.Errorf("plain entry should have no overrides")
	}

	// 2. Full override mapping
	paid := cfg.SubUrls[1]
	if paid.URL != "https://example.com/paid.yaml" || paid.Tag != "Paid" {
		t.Errorf("paid url/tag mismatch: %+v", paid)
	}
	if !paid.HasOverrides() {
		t.Errorf("paid entry should report HasOverrides=true")
	}
	if !paid.EffectiveAliveCheck() {
		t.Errorf("expected EffectiveAliveCheck=true")
	}
	if paid.EffectiveMediaCheck(true) {
		t.Errorf("expected EffectiveMediaCheck=false (overridden)")
	}
	if got := paid.EffectiveSpeedTestURL("https://global.example/dl"); got != "" {
		t.Errorf("expected speed-test:false to disable global speed URL, got %q", got)
	}
	if paid.EffectiveRenameNode(true) {
		t.Errorf("expected EffectiveRenameNode=false (overridden)")
	}
	if got := paid.EffectiveMinSpeed(512); got != 2048 {
		t.Errorf("EffectiveMinSpeed = %d, want 2048", got)
	}
	if got := paid.EffectiveDownloadMB(20); got != 5 {
		t.Errorf("EffectiveDownloadMB = %d, want 5", got)
	}
	if got := paid.EffectiveUA("default"); got != "CustomUA/1.0" {
		t.Errorf("EffectiveUA = %q, want CustomUA/1.0", got)
	}

	// 3. Per-sub speed-test-url overrides empty global speed-test-url
	dl := cfg.SubUrls[2]
	if got := dl.EffectiveSpeedTestURL(""); got != "https://speed.example.com/file" {
		t.Errorf("EffectiveSpeedTestURL(\"\") = %q", got)
	}
	if !cfg.HasAnySpeedTest() {
		t.Errorf("HasAnySpeedTest() should be true when a sub defines speed-test-url")
	}
}

func TestSubURLItem_InvalidKind(t *testing.T) {
	raw := `
sub-urls:
  - [a, b]
`
	var cfg Config
	if err := yaml.Unmarshal([]byte(raw), &cfg); err == nil {
		t.Fatalf("expected error for sequence item in sub-urls, got nil")
	}
}

func TestSubPolicy_NilSafeDefaults(t *testing.T) {
	var p *SubPolicy
	if p.HasOverrides() {
		t.Errorf("nil policy should have no overrides")
	}
	if !p.EffectiveAliveCheck() {
		t.Errorf("nil policy EffectiveAliveCheck should default to true")
	}
	if !p.EffectiveMediaCheck(true) || p.EffectiveMediaCheck(false) {
		t.Errorf("nil policy EffectiveMediaCheck should follow global")
	}
	if got := p.EffectiveSpeedTestURL("https://g.test"); got != "https://g.test" {
		t.Errorf("nil policy EffectiveSpeedTestURL = %q", got)
	}
	if !p.EffectiveRenameNode(true) || p.EffectiveRenameNode(false) {
		t.Errorf("nil policy EffectiveRenameNode should follow global")
	}
	if got := p.EffectiveMinSpeed(512); got != 512 {
		t.Errorf("nil policy EffectiveMinSpeed = %d", got)
	}
	if got := p.EffectiveDownloadMB(20); got != 20 {
		t.Errorf("nil policy EffectiveDownloadMB = %d", got)
	}
	if got := p.EffectiveUA("clash.meta"); got != "clash.meta" {
		t.Errorf("nil policy EffectiveUA = %q", got)
	}
}

func TestSubURLItem_MarshalRoundTrip(t *testing.T) {
	orig := Config{
		SubUrls: []SubURLItem{
			{URL: "https://example.com/a.yaml#A"},
			{
				URL: "https://example.com/b.yaml",
				Tag: "B",
				SubPolicy: SubPolicy{
					AliveCheck: boolPtr(false),
					SpeedTest:  boolPtr(false),
					MinSpeed:   intPtr(1024),
				},
			},
		},
	}
	data, err := yaml.Marshal(&orig)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	var decoded Config
	if err := yaml.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if len(decoded.SubUrls) != 2 {
		t.Fatalf("expected 2 items after round-trip, got %d", len(decoded.SubUrls))
	}
	if decoded.SubUrls[0].URL != "https://example.com/a.yaml#A" || decoded.SubUrls[0].HasOverrides() {
		t.Errorf("plain entry changed across round-trip: %+v", decoded.SubUrls[0])
	}
	if decoded.SubUrls[1].EffectiveAliveCheck() {
		t.Errorf("alive-check:false lost across round-trip")
	}
	if decoded.SubUrls[1].EffectiveSpeedTestURL("https://global") != "" {
		t.Errorf("speed-test:false lost across round-trip")
	}
	if decoded.SubUrls[1].EffectiveMinSpeed(0) != 1024 {
		t.Errorf("min-speed lost across round-trip")
	}
}

func TestDefaultConfigTemplate_Unmarshals(t *testing.T) {
	var cfg Config
	if err := yaml.Unmarshal(DefaultConfigTemplate, &cfg); err != nil {
		t.Fatalf("DefaultConfigTemplate failed to unmarshal: %v", err)
	}
	if len(cfg.SubUrls) == 0 {
		t.Errorf("expected default sub-urls to be non-empty")
	}
}
