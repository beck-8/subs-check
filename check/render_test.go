package check

import (
	"testing"

	"github.com/beck-8/subs-check/check/platform"
	"github.com/beck-8/subs-check/config"
	proxyutils "github.com/beck-8/subs-check/proxy"
)

// withConfig 临时替换 config.GlobalConfig 的内容,测试结束后还原。
// GlobalConfig 是 *Config 指针,这里通过指针解引用赋值,保证持有同一指针的代码照常工作。
func withConfig(t *testing.T, cfg config.Config, fn func()) {
	t.Helper()
	old := *config.GlobalConfig
	*config.GlobalConfig = cfg
	defer func() { *config.GlobalConfig = old }()
	fn()
}

func TestRenderName_RenameOff_NoTags(t *testing.T) {
	withConfig(t, config.Config{
		RenameNode: false,
		Platforms:  []string{"openai", "netflix"},
	}, func() {
		r := Result{
			Proxy: map[string]any{"name": "🇭🇰香港01"},
		}
		got := RenderName(r, false)
		want := "🇭🇰香港01"
		if got != want {
			t.Errorf("RenderName() = %q, want %q", got, want)
		}
	})
}

func TestRenderName_RenameOff_PreservesOriginalWithPipes(t *testing.T) {
	// 机场原名里就带 | 的情况,不能破坏它
	withConfig(t, config.Config{
		RenameNode: false,
		Platforms:  []string{},
	}, func() {
		r := Result{
			Proxy: map[string]any{"name": "🇺🇸美国01-0.1倍 | 电信联通移动推荐"},
		}
		got := RenderName(r, false)
		want := "🇺🇸美国01-0.1倍 | 电信联通移动推荐"
		if got != want {
			t.Errorf("RenderName() = %q, want %q", got, want)
		}
	})
}

func TestRenderName_RenameOff_WithMediaTags(t *testing.T) {
	withConfig(t, config.Config{
		RenameNode: false,
		Platforms:  []string{"openai", "netflix", "disney"},
	}, func() {
		r := Result{
			Proxy:   map[string]any{"name": "🇭🇰香港01"},
			Openai:  &platform.OpenAIResult{Full: true, Region: "HK"},
			Netflix: &platform.NetflixResult{Full: true, Region: "HK"},
			Disney:  &platform.DisneyResult{Unlocked: true, Region: "HK"},
		}
		got := RenderName(r, false)
		want := "🇭🇰香港01|GPT⁺-HK|NF-HK|D+-HK"
		if got != want {
			t.Errorf("RenderName() = %q, want %q", got, want)
		}
	})
}

func TestRenderName_PlatformsOrderMatters(t *testing.T) {
	// 标签顺序严格遵循 config.Platforms
	withConfig(t, config.Config{
		RenameNode: false,
		Platforms:  []string{"netflix", "openai"}, // 与上一个测试顺序相反
	}, func() {
		r := Result{
			Proxy:   map[string]any{"name": "n"},
			Openai:  &platform.OpenAIResult{Full: true, Region: "HK"},
			Netflix: &platform.NetflixResult{Full: true, Region: "HK"},
		}
		got := RenderName(r, false)
		want := "n|NF-HK|GPT⁺-HK"
		if got != want {
			t.Errorf("RenderName() = %q, want %q", got, want)
		}
	})
}

func TestRenderName_IncludeSpeedTrue(t *testing.T) {
	withConfig(t, config.Config{
		RenameNode:   false,
		SpeedTestUrl: "https://example.com/file",
		Platforms:    []string{},
	}, func() {
		r := Result{
			Proxy: map[string]any{"name": "n"},
			Speed: 5120, // 5.0 MB/s
		}
		got := RenderName(r, true)
		want := "n|5.0MB/s"
		if got != want {
			t.Errorf("RenderName() = %q, want %q", got, want)
		}
	})
}

func TestRenderName_IncludeSpeedFalse_NoSpeedTag(t *testing.T) {
	withConfig(t, config.Config{
		RenameNode:   false,
		SpeedTestUrl: "https://example.com/file",
		Platforms:    []string{},
	}, func() {
		r := Result{
			Proxy: map[string]any{"name": "n"},
			Speed: 5120,
		}
		got := RenderName(r, false) // filter 阶段调用时传 false
		want := "n"
		if got != want {
			t.Errorf("RenderName() = %q, want %q", got, want)
		}
	})
}

func TestRenderName_SpeedTagFormat_KB(t *testing.T) {
	withConfig(t, config.Config{
		RenameNode:   false,
		SpeedTestUrl: "https://example.com/file",
		Platforms:    []string{},
	}, func() {
		r := Result{
			Proxy: map[string]any{"name": "n"},
			Speed: 512, // < 1024,展示 KB/s
		}
		got := RenderName(r, true)
		want := "n|512KB/s"
		if got != want {
			t.Errorf("RenderName() = %q, want %q", got, want)
		}
	})
}

func TestRenderName_SpeedZero_NoSpeedTag(t *testing.T) {
	// Speed=0 表示未测速(ForceClose 场景),即使 includeSpeed=true 也不加标签
	withConfig(t, config.Config{
		RenameNode:   false,
		SpeedTestUrl: "https://example.com/file",
		Platforms:    []string{},
	}, func() {
		r := Result{
			Proxy: map[string]any{"name": "n"},
			Speed: 0,
		}
		got := RenderName(r, true)
		want := "n"
		if got != want {
			t.Errorf("RenderName() = %q, want %q", got, want)
		}
	})
}

func TestRenderName_SpeedBeforeMediaTags(t *testing.T) {
	// 锁定标签顺序: base | speed | media-tags | sub_tag
	withConfig(t, config.Config{
		RenameNode:   false,
		SpeedTestUrl: "https://example.com/file",
		Platforms:    []string{"openai", "netflix"},
	}, func() {
		r := Result{
			Proxy:   map[string]any{"name": "n", "sub_tag": "tag"},
			Speed:   5120, // 5.0MB/s
			Openai:  &platform.OpenAIResult{Full: true, Region: "HK"},
			Netflix: &platform.NetflixResult{Full: true, Region: "HK"},
		}
		got := RenderName(r, true)
		want := "n|5.0MB/s|GPT⁺-HK|NF-HK|tag"
		if got != want {
			t.Errorf("RenderName() = %q, want %q", got, want)
		}
	})
}

func TestRenderName_SubTagAppendedLast(t *testing.T) {
	withConfig(t, config.Config{
		RenameNode: false,
		Platforms:  []string{"disney"},
	}, func() {
		r := Result{
			Proxy:  map[string]any{"name": "n", "sub_tag": "my-sub"},
			Disney: &platform.DisneyResult{Unlocked: true},
		}
		got := RenderName(r, false)
		want := "n|D+|my-sub"
		if got != want {
			t.Errorf("RenderName() = %q, want %q", got, want)
		}
	})
}

func TestRenderName_IPRiskTag(t *testing.T) {
	withConfig(t, config.Config{
		RenameNode: false,
		Platforms:  []string{"iprisk"},
	}, func() {
		r := Result{
			Proxy:  map[string]any{"name": "n"},
			IPRisk: "5%",
		}
		got := RenderName(r, false)
		want := "n|5%"
		if got != want {
			t.Errorf("RenderName() = %q, want %q", got, want)
		}
	})
}

func TestRenderName_RenameOnWithCountry(t *testing.T) {
	proxyutils.ResetRenameCounter()
	withConfig(t, config.Config{
		RenameNode: true,
		NodePrefix: "PREFIX-",
		Platforms:  []string{},
	}, func() {
		r := Result{
			Proxy:   map[string]any{"name": "original"},
			Country: "HK",
		}
		got := RenderName(r, false)
		if got == "original" {
			t.Errorf("RenderName() should not use original name when RenameNode=true, got %q", got)
		}
		if len(got) < len("PREFIX-") || got[:len("PREFIX-")] != "PREFIX-" {
			t.Errorf("RenderName() should start with prefix, got %q", got)
		}
		if !stringContains(got, "HK") {
			t.Errorf("RenderName() should contain country code HK, got %q", got)
		}
	})
}

func TestRenderName_RenameOnButEmptyCountry_UsesOtherFallback(t *testing.T) {
	// 重命名开启但 Country 为空(Phase 2 查询失败),应走 ❓Other 兜底
	// 而不是回退到原名,否则上游带 |speed|media 尾缀的脏名会透传进来再被叠加。
	proxyutils.ResetRenameCounter()
	withConfig(t, config.Config{
		RenameNode: true,
		NodePrefix: "PREFIX-",
		Platforms:  []string{},
	}, func() {
		r := Result{
			Proxy:   map[string]any{"name": "🇹🇼原名|745KB/s|YT-TW"},
			Country: "",
		}
		got := RenderName(r, false)
		if got == "🇹🇼原名|745KB/s|YT-TW" {
			t.Errorf("RenderName() should not preserve polluted original name when RenameNode=true, got %q", got)
		}
		if len(got) < len("PREFIX-") || got[:len("PREFIX-")] != "PREFIX-" {
			t.Errorf("RenderName() should start with prefix, got %q", got)
		}
		if !stringContains(got, "Other") {
			t.Errorf("RenderName() should fall back to Other when Country is empty, got %q", got)
		}
	})
}

func TestRenderNameParts_MatchesRenderName(t *testing.T) {
	withConfig(t, config.Config{
		RenameNode:   false,
		SpeedTestUrl: "https://speed.example.com",
		Platforms:    []string{"openai", "netflix", "disney"},
	}, func() {
		r := Result{
			Proxy:   map[string]any{"name": "🇭🇰香港01", "sub_tag": "机场A"},
			Speed:   2048,
			Netflix: &platform.NetflixResult{Full: true, Region: "HK"},
		}
		p := RenderNameParts(r, true)
		if got, want := p.String(), RenderName(r, true); got != want {
			t.Errorf("NameParts.String() = %q, RenderName() = %q", got, want)
		}
		if p.Base != "🇭🇰香港01" || p.SpeedTag != "2.0MB/s" || p.SubTag != "机场A" {
			t.Errorf("parts = %+v", p)
		}
		// Misses are kept so the page can show "not unlocked".
		want := []MediaTag{{Platform: "openai"}, {Platform: "netflix", Tag: "NF-HK"}, {Platform: "disney"}}
		if len(p.Media) != len(want) {
			t.Fatalf("media = %+v, want %+v", p.Media, want)
		}
		for i := range want {
			if p.Media[i] != want[i] {
				t.Errorf("media[%d] = %+v, want %+v", i, p.Media[i], want[i])
			}
		}
	})
}

// 辅助函数
func stringContains(s, substr string) bool {
	for i := 0; i+len(substr) <= len(s); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

func TestRenderName_PerSubPolicyOverrides(t *testing.T) {
	proxyutils.ResetRenameCounter()

	// 1. Global rename-node:true + speed-test-url set, overridden to false on this sub
	withConfig(t, config.Config{
		RenameNode:   true,
		SpeedTestUrl: "https://speed.example.com",
		Platforms:    []string{"openai"},
	}, func() {
		r := Result{
			Proxy:   map[string]any{"name": "🇯🇵 JPN 日本 01", "sub_tag": "Moo"},
			Country: "HK",
			Speed:   2048,
			Openai:  &platform.OpenAIResult{Full: true, Region: "JP"},
			Policy: &config.SubPolicy{
				RenameNode: boolPtr(false),
				SpeedTest:  boolPtr(false),
			},
		}
		got := RenderName(r, true)
		want := "🇯🇵 JPN 日本 01|GPT⁺-JP|Moo"
		if got != want {
			t.Errorf("RenderName() = %q, want %q", got, want)
		}
	})

	// 2. Global rename-node:false + speed-test-url:"", overridden to true + custom speed URL on this sub
	proxyutils.ResetRenameCounter()
	withConfig(t, config.Config{
		RenameNode:   false,
		SpeedTestUrl: "",
		Platforms:    []string{},
	}, func() {
		r := Result{
			Proxy:   map[string]any{"name": "清远在逃白切鸡", "sub_tag": "五喵"},
			Country: "US",
			Speed:   3072,
			Policy: &config.SubPolicy{
				RenameNode:   boolPtr(true),
				SpeedTestUrl: "https://custom.speed/file",
			},
		}
		got := RenderName(r, true)
		if !stringContains(got, "US_1|3.0MB/s|五喵") {
			t.Errorf("RenderName() = %q, expected renamed US_1 with 3.0MB/s tag", got)
		}
	})
}
