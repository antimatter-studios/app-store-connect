package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// ScalarString accepts YAML strings and integers (for build_number), but rejects
// unquoted floats so a version like 1.0 cannot silently become "1".
type ScalarString string

func (s *ScalarString) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.ScalarNode {
		return fmt.Errorf("must be a scalar string")
	}
	switch node.Tag {
	case "!!str", "!!int":
		*s = ScalarString(node.Value)
		return nil
	case "!!float":
		return fmt.Errorf("unquoted number %q is ambiguous; quote it as %q", node.Value, node.Value)
	default:
		return fmt.Errorf("must be a string, not %s", node.Tag)
	}
}

type Config struct {
	Apps        map[string]AppConfig `yaml:"apps"`
	BaseDir     string               `yaml:"-"`
	Credentials *CredentialsConfig   `yaml:"credentials,omitempty"`
	cleanup     func()
	mask        []string
}

type CredentialsConfig struct {
	KeyID      string `yaml:"key_id,omitempty"`
	IssuerID   string `yaml:"issuer_id,omitempty"`
	KeyFile    string `yaml:"key_file,omitempty"`
	PrivateKey string `yaml:"private_key,omitempty"`
}

func (c *Config) Cleanup() {
	if c != nil && c.cleanup != nil {
		c.cleanup()
		c.cleanup = nil
	}
}

func (c *Config) MaskValues() []string {
	if c == nil {
		return nil
	}
	return c.mask
}

type AppConfig struct {
	Name             string                  `yaml:"name"`
	BundleID         string                  `yaml:"bundle_id"`
	AppStoreName     string                  `yaml:"app_store_name,omitempty"`
	SKU              string                  `yaml:"sku,omitempty"`
	PrimaryLocale    string                  `yaml:"primary_locale,omitempty"`
	Versions         []VersionConfig         `yaml:"versions,omitempty"`
	BetaGroups       []GroupConfig           `yaml:"beta_groups,omitempty"`
	Testers          []TesterConfig          `yaml:"testers,omitempty"`
	Metadata         map[string]ScalarString `yaml:"metadata,omitempty"`
	Categories       *CategoriesConfig       `yaml:"categories,omitempty"`
	AgeRating        map[string]any          `yaml:"age_rating,omitempty"`
	ExportCompliance *ExportComplianceConfig `yaml:"export_compliance,omitempty"`
	Signing          *SigningConfig          `yaml:"signing,omitempty"`
}

type SigningConfig struct {
	Capabilities []string           `yaml:"capabilities,omitempty"`
	Identifiers  []IdentifierConfig `yaml:"identifiers,omitempty"`
	Profiles     []ProfileConfig    `yaml:"profiles,omitempty"`
}

type IdentifierConfig struct {
	BundleID     string   `yaml:"bundle_id"`
	Name         string   `yaml:"name,omitempty"`
	Capabilities []string `yaml:"capabilities,omitempty"`
}

type ProfileConfig struct {
	Name            string `yaml:"name"`
	Type            string `yaml:"type,omitempty"`
	BundleID        string `yaml:"bundle_id,omitempty"`
	CertificateType string `yaml:"certificate_type,omitempty"`
}

type VersionConfig struct {
	Version             ScalarString                  `yaml:"version"`
	Platform            string                        `yaml:"platform,omitempty"`
	Locale              string                        `yaml:"locale,omitempty"`
	ReleaseType         string                        `yaml:"release_type,omitempty"`
	EarliestReleaseDate string                        `yaml:"earliest_release_date,omitempty"`
	AttachBuild         *AttachBuildConfig            `yaml:"attach_build,omitempty"`
	Metadata            map[string]ScalarString       `yaml:"metadata,omitempty"`
	Screenshots         map[string][]ScreenshotConfig `yaml:"screenshots,omitempty"`
	ReviewDetails       *ReviewDetailsConfig          `yaml:"review_details,omitempty"`
}

type AttachBuildConfig struct {
	Strategy         string       `yaml:"strategy,omitempty"`
	BuildNumber      ScalarString `yaml:"build_number,omitempty"`
	MarketingVersion ScalarString `yaml:"marketing_version,omitempty"`
}

type GroupConfig struct {
	Name                 string `yaml:"name"`
	IsInternal           *bool  `yaml:"is_internal,omitempty"`
	HasAccessToAllBuilds *bool  `yaml:"has_access_to_all_builds,omitempty"`
}

type TesterConfig struct {
	Email      string   `yaml:"email"`
	FirstName  string   `yaml:"first_name,omitempty"`
	LastName   string   `yaml:"last_name,omitempty"`
	BetaGroups []string `yaml:"beta_groups,omitempty"`
}

var (
	envPattern     = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(?::-([^}]*))?\}`)
	versionPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+){0,2}$`)
)

// LoadConfig reads YAML using default Trove detection.
func LoadConfig(path string) (*Config, error) {
	return LoadConfigWithOptions(path, LoadOptions{})
}

// LoadConfigWithOptions reads YAML, resolves external value sources
// ({env: KEY} and {trove: ...}), expands ${VAR} / ${VAR:-default}, validates
// the tree and fills defaults. Resolved source values are masked in plan output.
func LoadConfigWithOptions(path string, options LoadOptions) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read config %s: %w", path, err)
	}
	var node yaml.Node
	if err := yaml.Unmarshal(raw, &node); err != nil {
		return nil, fmt.Errorf("invalid YAML in %s: %w", path, err)
	}
	state := &loadState{options: options}
	if err := state.expandNode(&node); err != nil {
		state.cleanup()
		return nil, err
	}
	expanded, err := yaml.Marshal(&node)
	if err != nil {
		state.cleanup()
		return nil, err
	}
	decoder := yaml.NewDecoder(bytes.NewBuffer(expanded))
	decoder.KnownFields(true)
	var config Config
	if err := decoder.Decode(&config); err != nil {
		state.cleanup()
		return nil, fmt.Errorf("invalid YAML in %s: %w", path, err)
	}
	if config.Apps == nil {
		state.cleanup()
		return nil, fmt.Errorf("config must have an apps mapping")
	}
	if len(config.Apps) == 0 {
		state.cleanup()
		return nil, fmt.Errorf("config must define at least one app under apps")
	}
	for _, key := range sortedKeys(config.Apps) {
		normalized, err := normalizeApp(key, config.Apps[key])
		if err != nil {
			state.cleanup()
			return nil, err
		}
		config.Apps[key] = normalized
	}
	config.BaseDir = filepath.Dir(path)
	config.cleanup = state.cleanup
	config.mask = state.masks
	return &config, nil
}

// expandNode resolves source mappings and expands ${VAR} / ${VAR:-default} in
// scalar string values, never in comments.
func (s *loadState) expandNode(node *yaml.Node) error {
	if node == nil {
		return nil
	}
	if handled, err := s.resolveSourceNode(node); handled || err != nil {
		return err
	}
	if node.Kind == yaml.ScalarNode && node.Tag == "!!str" && strings.Contains(node.Value, "${") {
		var firstErr error
		node.Value = envPattern.ReplaceAllStringFunc(node.Value, func(match string) string {
			if firstErr != nil {
				return match
			}
			parts := envPattern.FindStringSubmatch(match)
			name, fallback := parts[1], parts[2]
			value, ok := os.LookupEnv(name)
			if !ok || value == "" {
				if strings.Contains(match, ":-") {
					return fallback
				}
				firstErr = fmt.Errorf("config references unset environment variable %s", name)
				return match
			}
			s.addMask(value)
			return value
		})
		return firstErr
	}
	for _, child := range node.Content {
		if err := s.expandNode(child); err != nil {
			return err
		}
	}
	return nil
}

func normalizeApp(key string, app AppConfig) (AppConfig, error) {
	where := "apps." + key
	if strings.TrimSpace(app.Name) == "" {
		return app, fmt.Errorf("%s.name is required", where)
	}
	if strings.TrimSpace(app.BundleID) == "" {
		return app, fmt.Errorf("%s.bundle_id is required", where)
	}
	if app.AppStoreName == "" {
		app.AppStoreName = app.Name
	}
	if app.PrimaryLocale == "" {
		app.PrimaryLocale = "en-US"
	}
	seenVersions := map[string]bool{}
	for i := range app.Versions {
		v := &app.Versions[i]
		vw := fmt.Sprintf("%s.versions[%d]", where, i)
		if v.Version == "" {
			return app, fmt.Errorf("%s.version is required", vw)
		}
		if !versionPattern.MatchString(string(v.Version)) {
			return app, fmt.Errorf("%s.version %q must look like 1.0 or 1.0.1", vw, v.Version)
		}
		if v.Platform == "" {
			v.Platform = "IOS"
		}
		switch v.Platform {
		case "IOS", "MAC_OS", "TV_OS", "VISION_OS":
		default:
			return app, fmt.Errorf("%s.platform %q is not a known platform", vw, v.Platform)
		}
		if v.Locale == "" {
			v.Locale = app.PrimaryLocale
		}
		if v.ReleaseType == "" {
			v.ReleaseType = "MANUAL"
		}
		switch v.ReleaseType {
		case "MANUAL", "AFTER_APPROVAL", "SCHEDULED":
		default:
			return app, fmt.Errorf("%s.release_type %q must be MANUAL, AFTER_APPROVAL or SCHEDULED", vw, v.ReleaseType)
		}
		vkey := v.Platform + "/" + string(v.Version)
		if seenVersions[vkey] {
			return app, fmt.Errorf("%s: duplicate version %s for %s", vw, v.Version, v.Platform)
		}
		seenVersions[vkey] = true
		if v.AttachBuild != nil {
			a := v.AttachBuild
			if a.Strategy == "" {
				a.Strategy = "latest_processed"
			}
			switch a.Strategy {
			case "latest_processed":
				if a.BuildNumber != "" {
					return app, fmt.Errorf("%s.attach_build.build_number cannot be used with strategy latest_processed", vw)
				}
			case "build_number":
				if a.BuildNumber == "" {
					return app, fmt.Errorf("%s.attach_build.build_number is required for strategy build_number", vw)
				}
				for _, r := range string(a.BuildNumber) {
					if r < '0' || r > '9' {
						return app, fmt.Errorf("%s.attach_build.build_number must be digits", vw)
					}
				}
			default:
				return app, fmt.Errorf("%s.attach_build.strategy must be latest_processed or build_number", vw)
			}
			if a.MarketingVersion != "" && !versionPattern.MatchString(string(a.MarketingVersion)) {
				return app, fmt.Errorf("%s.attach_build.marketing_version must look like 0.30.0", vw)
			}
		}
	}
	groups := map[string]bool{}
	for i := range app.BetaGroups {
		group := &app.BetaGroups[i]
		gw := fmt.Sprintf("%s.beta_groups[%d]", where, i)
		if strings.TrimSpace(group.Name) == "" {
			return app, fmt.Errorf("%s.name is required", gw)
		}
		if groups[group.Name] {
			return app, fmt.Errorf("%s: duplicate beta group %q", gw, group.Name)
		}
		groups[group.Name] = true
		if group.IsInternal == nil {
			value := true
			group.IsInternal = &value
		}
		if group.HasAccessToAllBuilds == nil {
			value := true
			group.HasAccessToAllBuilds = &value
		}
	}
	seenEmails := map[string]bool{}
	for i := range app.Testers {
		tester := &app.Testers[i]
		tw := fmt.Sprintf("%s.testers[%d]", where, i)
		if strings.TrimSpace(tester.Email) == "" {
			return app, fmt.Errorf("%s.email is required", tw)
		}
		lower := strings.ToLower(tester.Email)
		if seenEmails[lower] {
			return app, fmt.Errorf("%s: duplicate tester email %q", tw, tester.Email)
		}
		seenEmails[lower] = true
		seenGroups := map[string]bool{}
		for _, name := range tester.BetaGroups {
			if !groups[name] {
				return app, fmt.Errorf("%s.beta_groups references undeclared beta group %q", tw, name)
			}
			if seenGroups[name] {
				return app, fmt.Errorf("%s.beta_groups repeats %q", tw, name)
			}
			seenGroups[name] = true
		}
	}
	if err := normalizeAppExtras(&app, where); err != nil {
		return app, err
	}
	return app, nil
}

// SelectApps returns config keys matching selectors (key, name, bundle_id or
// app_store_name, case-insensitive). Empty selectors return every app.
func SelectApps(config *Config, selectors []string) ([]string, error) {
	all := sortedKeys(config.Apps)
	if len(selectors) == 0 {
		return all, nil
	}
	wanted := map[string]bool{}
	for _, selector := range selectors {
		for _, part := range strings.Split(selector, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				wanted[part] = true
			}
		}
	}
	selected := map[string]bool{}
	var unknown []string
	for _, selector := range sortedKeys(wanted) {
		matched := false
		for _, key := range all {
			app := config.Apps[key]
			if strings.EqualFold(selector, key) || strings.EqualFold(selector, app.Name) ||
				strings.EqualFold(selector, app.BundleID) || strings.EqualFold(selector, app.AppStoreName) {
				selected[key] = true
				matched = true
			}
		}
		if !matched {
			unknown = append(unknown, selector)
		}
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("unknown app %s (configured: %s)", strings.Join(unknown, ", "), strings.Join(all, ", "))
	}
	var result []string
	for _, key := range all {
		if selected[key] {
			result = append(result, key)
		}
	}
	return result, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func boolValue(p *bool) bool {
	return p != nil && *p
}
