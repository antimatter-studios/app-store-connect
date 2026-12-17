package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	defaultTroveEntry      = "Apple/AppStoreConnectAPI/AuthKey_967GQ99YDN.p8"
	defaultTroveAttachment = "AuthKey_967GQ99YDN.p8"
)

// CredentialOptions are the explicit CLI flags for Trove credential lookup.
// Environment variables fill the same fields when flags are omitted.
type CredentialOptions struct {
	TroveVault      string
	TroveEntry      string
	TroveAttachment string
	TroveEnv        string
	NoTrove         bool
}

// Credentials are resolved App Store Connect API credentials. They are never
// printed; Cleanup removes any temporary key file created from a Trove lookup.
type Credentials struct {
	KeyID    string
	IssuerID string
	KeyFile  string
	Source   string
	cleanup  func()
}

func (c *Credentials) Cleanup() {
	if c != nil && c.cleanup != nil {
		c.cleanup()
		c.cleanup = nil
	}
}

func envTruthy(name string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func findTroveEnvFile(vault string, explicit string) (string, error) {
	if explicit != "" {
		if info, err := os.Stat(explicit); err != nil || info.IsDir() {
			return "", fmt.Errorf("Trove env file %s is not readable", explicit)
		}
		return explicit, nil
	}
	if given := strings.TrimSpace(os.Getenv("ASC_TROVE_ENV")); given != "" {
		if info, err := os.Stat(given); err != nil || info.IsDir() {
			return "", fmt.Errorf("Trove env file %s is not readable", given)
		}
		return given, nil
	}
	var candidates []string
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(wd, ".env.trove.yaml"), filepath.Join(wd, ".env.trove"))
	}
	if vault != "" {
		dir := filepath.Dir(vault)
		candidates = append(candidates, filepath.Join(dir, ".env.trove.yaml"), filepath.Join(dir, ".env.trove"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, ".env.trove.yaml"), filepath.Join(home, ".env.trove"))
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", nil
}

func troveEnvHave() bool {
	for _, path := range []string{".env.trove.yaml", ".env.trove"} {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return true
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		for _, name := range []string{".env.trove.yaml", ".env.trove"} {
			if info, err := os.Stat(filepath.Join(home, name)); err == nil && !info.IsDir() {
				return true
			}
		}
	}
	return false
}

func flatEnvCredentials(note string) (*Credentials, error) {
	keyID := os.Getenv("ASC_KEY_ID")
	issuerID := os.Getenv("ASC_ISSUER_ID")
	keyFile := os.Getenv("ASC_KEY_FILE")
	var missing []string
	if keyID == "" {
		missing = append(missing, "ASC_KEY_ID")
	}
	if issuerID == "" {
		missing = append(missing, "ASC_ISSUER_ID")
	}
	if keyFile == "" {
		missing = append(missing, "ASC_KEY_FILE")
	}
	if len(missing) > 0 {
		hint := ""
		if note != "" {
			hint = " (" + note + ")"
		}
		return nil, fmt.Errorf("%s not set%s; set the flat ASC_* variables or configure Trove with TROVE_VAULT / --trove-vault / .env.trove.yaml",
			strings.Join(missing, ", "), hint)
	}
	info, err := os.Stat(keyFile)
	if err != nil || info.IsDir() {
		return nil, fmt.Errorf("ASC_KEY_FILE does not point to a readable file")
	}
	return &Credentials{KeyID: keyID, IssuerID: issuerID, KeyFile: keyFile, Source: "env"}, nil
}

func runTrove(trovePath string, args ...string) ([]byte, error) {
	command := exec.Command(trovePath, args...)
	// Discard stderr and never include stdout in errors: Trove output may hold
	// entry data or key material. Only the exit status is reported.
	command.Stderr = nil
	stdout, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("%v", err)
	}
	return stdout, nil
}

func troveArgs(vault, envFile string, rest ...string) []string {
	var args []string
	if vault != "" {
		args = append(args, "--vault", vault)
	}
	if envFile != "" {
		args = append(args, "--env="+envFile)
	}
	return append(args, rest...)
}

func parseTroveShow(raw []byte) (keyID, issuerID string, attachments []string, err error) {
	var document struct {
		Fields      map[string]any `json:"fields"`
		Attachments []string       `json:"attachments"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		return "", "", nil, fmt.Errorf("trove show returned invalid JSON")
	}
	for name, value := range document.Fields {
		text, ok := value.(string)
		if !ok {
			continue
		}
		switch {
		case strings.EqualFold(name, "About.KeyID"):
			keyID = text
		case strings.EqualFold(name, "About.IssuerID"):
			issuerID = text
		}
	}
	if keyID == "" {
		return "", "", nil, fmt.Errorf("Trove entry is missing custom field About.KeyID")
	}
	if issuerID == "" {
		return "", "", nil, fmt.Errorf("Trove entry is missing custom field About.IssuerID")
	}
	return keyID, issuerID, document.Attachments, nil
}

func resolveFromTrove(trovePath, vault, envFile, entry, attachment string) (*Credentials, error) {
	if vault != "" {
		if info, err := os.Stat(vault); err != nil || info.IsDir() {
			return nil, fmt.Errorf("Trove vault %s is not readable", vault)
		}
	}
	if envFile != "" {
		// Pass an absolute path so trove resolves it from its own cwd safely.
		if absolute, err := filepath.Abs(envFile); err == nil {
			envFile = absolute
		}
	}
	showArgs := troveArgs(vault, envFile, "show", "--json", entry)
	raw, err := runTrove(trovePath, showArgs...)
	if err != nil {
		return nil, fmt.Errorf("trove show failed: %w", err)
	}
	keyID, issuerID, attachments, err := parseTroveShow(raw)
	if err != nil {
		return nil, err
	}
	if attachment == "" {
		attachment = defaultTroveAttachment
		if strings.HasSuffix(entry, ".p8") {
			attachment = filepath.Base(entry)
		}
	}
	found := false
	for _, name := range attachments {
		if name == attachment {
			found = true
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("Trove entry %s has no attachment %s", entry, attachment)
	}
	dir, err := os.MkdirTemp("", "asc-trove-key-*")
	if err != nil {
		return nil, fmt.Errorf("cannot create private temp directory for the Trove key: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	if err := os.Chmod(dir, 0o700); err != nil {
		cleanup()
		return nil, fmt.Errorf("cannot secure temp directory for the Trove key")
	}
	keyFile := filepath.Join(dir, "AuthKey.p8")
	getArgs := troveArgs(vault, envFile, "get", "file", entry, "--name", attachment, "--out", keyFile)
	if _, err := runTrove(trovePath, getArgs...); err != nil {
		cleanup()
		return nil, fmt.Errorf("trove get file failed: %w", err)
	}
	info, err := os.Stat(keyFile)
	if err != nil || info.IsDir() || info.Size() == 0 {
		cleanup()
		return nil, fmt.Errorf("trove did not write the key attachment %s", attachment)
	}
	if err := os.Chmod(keyFile, 0o600); err != nil {
		cleanup()
		return nil, fmt.Errorf("cannot secure the extracted Trove key")
	}
	return &Credentials{
		KeyID: keyID, IssuerID: issuerID, KeyFile: keyFile,
		Source: "trove", cleanup: cleanup,
	}, nil
}

func resolveInlineCredentials(cfg *CredentialsConfig) (*Credentials, error) {
	if cfg == nil || (cfg.KeyID == "" && cfg.IssuerID == "" && cfg.KeyFile == "" && cfg.PrivateKey == "") {
		return nil, nil
	}
	if cfg.KeyID == "" || cfg.IssuerID == "" || (cfg.KeyFile == "" && cfg.PrivateKey == "") {
		return nil, fmt.Errorf("config credentials must set key_id, issuer_id and key_file or private_key")
	}
	if cfg.KeyFile != "" {
		info, err := os.Stat(cfg.KeyFile)
		if err != nil || info.IsDir() {
			return nil, fmt.Errorf("config credentials.key_file is not a readable file")
		}
		return &Credentials{KeyID: cfg.KeyID, IssuerID: cfg.IssuerID, KeyFile: cfg.KeyFile, Source: "config"}, nil
	}
	// private_key may be a path (e.g. from an attachment source) or PEM bytes
	// (literal, {env: ...} or {trove: ...}).
	if !strings.Contains(cfg.PrivateKey, "-----BEGIN") {
		if info, err := os.Stat(cfg.PrivateKey); err == nil && !info.IsDir() {
			return &Credentials{KeyID: cfg.KeyID, IssuerID: cfg.IssuerID, KeyFile: cfg.PrivateKey, Source: "config"}, nil
		}
		return nil, fmt.Errorf("config credentials.private_key is neither a readable file nor PEM private key bytes")
	}
	dir, err := os.MkdirTemp("", "asc-config-key-*")
	if err != nil {
		return nil, fmt.Errorf("cannot create private temp directory for the config private key")
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	if err := os.Chmod(dir, 0o700); err != nil {
		cleanup()
		return nil, fmt.Errorf("cannot secure temp directory for the config private key")
	}
	keyFile := filepath.Join(dir, "AuthKey.p8")
	if err := os.WriteFile(keyFile, []byte(cfg.PrivateKey), 0o600); err != nil {
		cleanup()
		return nil, fmt.Errorf("cannot write the config private key")
	}
	return &Credentials{KeyID: cfg.KeyID, IssuerID: cfg.IssuerID, KeyFile: keyFile, Source: "config", cleanup: cleanup}, nil
}

// ResolveCredentials resolves credentials with this precedence:
//
//  1. A credentials block in the YAML config (already resolved from literal,
//     {env: ...} or {trove: ...} sources).
//  2. Explicit/implicit Trove configuration: --trove-vault, ASC_TROVE_VAULT,
//     ASC_TROVE_ENTRY/--trove-entry, or TROVE_VAULT (or a detected
//     .env.trove.yaml/.env.trove plus trove). Trove is used when trove is on
//     PATH; if Trove is configured but fails, that error is returned rather
//     than silently using a different identity. --no-trove / ASC_NO_TROVE=1
//     disables Trove.
//  3. Flat environment variables ASC_KEY_ID, ASC_ISSUER_ID, ASC_KEY_FILE.
func ResolveCredentials(options CredentialOptions, inline ...*CredentialsConfig) (*Credentials, error) {
	if len(inline) > 0 {
		creds, err := resolveInlineCredentials(inline[0])
		if err != nil || creds != nil {
			return creds, err
		}
	}
	noTrove := options.NoTrove || envTruthy("ASC_NO_TROVE")
	envFileFlag := firstNonEmpty(options.TroveEnv)
	flagVault := firstNonEmpty(options.TroveVault)
	envVault := strings.TrimSpace(os.Getenv("ASC_TROVE_VAULT"))
	troveVaultEnv := strings.TrimSpace(os.Getenv("TROVE_VAULT"))
	vault := firstNonEmpty(flagVault, envVault, troveVaultEnv)
	flagEntry := firstNonEmpty(options.TroveEntry, os.Getenv("ASC_TROVE_ENTRY"))
	entry := firstNonEmpty(flagEntry, defaultTroveEntry)
	attachment := firstNonEmpty(options.TroveAttachment, os.Getenv("ASC_TROVE_ATTACHMENT"), defaultTroveAttachment)
	explicitTrove := flagVault != "" || envVault != "" || flagEntry != "" || envFileFlag != "" || options.TroveAttachment != "" || os.Getenv("ASC_TROVE_ATTACHMENT") != ""

	if !noTrove {
		troveConfigured := explicitTrove || troveVaultEnv != "" || os.Getenv("TROVE_SESSION") != "" || troveEnvHave()
		if troveConfigured {
			trovePath, err := exec.LookPath("trove")
			if err != nil {
				if explicitTrove || troveVaultEnv != "" {
					return nil, fmt.Errorf("Trove credentials are configured but the trove CLI was not found on PATH; install trove or use ASC_* env vars (or --no-trove)")
				}
				// .env.trove.yaml exists but Trove is not installed: fall back.
				return flatEnvCredentials("trove CLI not found")
			}
			envFile, err := findTroveEnvFile(vault, envFileFlag)
			if err != nil {
				return nil, err
			}
			// If only .env.trove.yaml was detected and there is no vault and no
			// daemon session, Trove can still try daemon mode; a clear error is
			// better than silently reading a different identity.
			return resolveFromTrove(trovePath, vault, envFile, entry, attachment)
		}
	}
	return flatEnvCredentials("")
}
