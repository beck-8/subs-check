package config

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// SubPolicy holds optional per-subscription overrides for the check pipeline.
// Any nil / empty field inherits the corresponding global Config setting.
type SubPolicy struct {
	AliveCheck   *bool  `yaml:"alive-check,omitempty"`
	MediaCheck   *bool  `yaml:"media-check,omitempty"`
	SpeedTest    *bool  `yaml:"speed-test,omitempty"`
	SpeedTestUrl string `yaml:"speed-test-url,omitempty"`
	RenameNode   *bool  `yaml:"rename-node,omitempty"`
	MinSpeed     *int   `yaml:"min-speed,omitempty"`
	DownloadMB   *int   `yaml:"download-mb,omitempty"`
	UA           string `yaml:"ua,omitempty"`
}

// HasOverrides reports whether any per-subscription override is explicitly set.
func (p *SubPolicy) HasOverrides() bool {
	if p == nil {
		return false
	}
	return p.AliveCheck != nil ||
		p.MediaCheck != nil ||
		p.SpeedTest != nil ||
		strings.TrimSpace(p.SpeedTestUrl) != "" ||
		p.RenameNode != nil ||
		p.MinSpeed != nil ||
		p.DownloadMB != nil ||
		strings.TrimSpace(p.UA) != ""
}

// EffectiveAliveCheck returns whether alive checking should run for this node.
// Defaults to true when not overridden.
func (p *SubPolicy) EffectiveAliveCheck() bool {
	if p != nil && p.AliveCheck != nil {
		return *p.AliveCheck
	}
	return true
}

// EffectiveMediaCheck returns the effective media-check setting.
func (p *SubPolicy) EffectiveMediaCheck(global bool) bool {
	if p != nil && p.MediaCheck != nil {
		return *p.MediaCheck
	}
	return global
}

// EffectiveSpeedTestURL resolves the speed-test URL for this node.
// An explicit speed-test: false disables speed testing (returns "") even when
// a global speed-test-url is configured; a per-subscription speed-test-url
// enables speed testing for this subscription even when the global URL is empty.
func (p *SubPolicy) EffectiveSpeedTestURL(globalURL string) string {
	if p != nil {
		if p.SpeedTest != nil && !*p.SpeedTest {
			return ""
		}
		if u := strings.TrimSpace(p.SpeedTestUrl); u != "" {
			return u
		}
	}
	return globalURL
}

// EffectiveRenameNode returns the effective rename-node setting.
func (p *SubPolicy) EffectiveRenameNode(global bool) bool {
	if p != nil && p.RenameNode != nil {
		return *p.RenameNode
	}
	return global
}

// EffectiveMinSpeed returns the effective minimum speed threshold (KB/s).
func (p *SubPolicy) EffectiveMinSpeed(global int) int {
	if p != nil && p.MinSpeed != nil {
		return *p.MinSpeed
	}
	return global
}

// EffectiveDownloadMB returns the effective per-node download limit (MB).
func (p *SubPolicy) EffectiveDownloadMB(global int) int {
	if p != nil && p.DownloadMB != nil {
		return *p.DownloadMB
	}
	return global
}

// EffectiveUA returns the effective User-Agent for fetching the subscription.
func (p *SubPolicy) EffectiveUA(global string) string {
	if p != nil {
		if ua := strings.TrimSpace(p.UA); ua != "" {
			return ua
		}
	}
	return global
}

// SubURLItem represents one entry in sub-urls.
// It unmarshals from either a plain URL string (backward-compatible) or a YAML
// mapping with optional per-subscription overrides.
type SubURLItem struct {
	URL       string `yaml:"url"`
	Tag       string `yaml:"tag,omitempty"`
	SubPolicy `yaml:",inline"`
}

// UnmarshalYAML accepts either a scalar URL string or a mapping object.
func (s *SubURLItem) UnmarshalYAML(value *yaml.Node) error {
	switch value.Kind {
	case yaml.ScalarNode:
		var raw string
		if err := value.Decode(&raw); err != nil {
			return err
		}
		*s = SubURLItem{URL: raw}
		return nil
	case yaml.MappingNode:
		type rawSubURLItem SubURLItem
		var tmp rawSubURLItem
		if err := value.Decode(&tmp); err != nil {
			return err
		}
		*s = SubURLItem(tmp)
		return nil
	default:
		return fmt.Errorf("sub-urls entry must be a string or mapping, got kind %d", value.Kind)
	}
}

// MarshalYAML emits a plain string when no per-subscription fields are set,
// keeping round-tripped configs compact and readable.
func (s SubURLItem) MarshalYAML() (any, error) {
	if strings.TrimSpace(s.Tag) == "" && !s.SubPolicy.HasOverrides() {
		return s.URL, nil
	}
	type rawSubURLItem SubURLItem
	return rawSubURLItem(s), nil
}

// HasAnySpeedTest reports whether speed testing is enabled globally or on at
// least one per-subscription entry.
func (c *Config) HasAnySpeedTest() bool {
	if c == nil {
		return false
	}
	if strings.TrimSpace(c.SpeedTestUrl) != "" {
		return true
	}
	for i := range c.SubUrls {
		if c.SubUrls[i].SubPolicy.EffectiveSpeedTestURL("") != "" {
			return true
		}
	}
	return false
}
