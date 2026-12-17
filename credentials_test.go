package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fakeTroveScript = `#!/bin/sh
printf '%s\n' "$*" >> "$FAKE_TROVE_LOG"
case " $* " in
  *" resolve "*)
    case " $* " in
      *" trove://Infra/apps/bundle "*) printf 'com.example.resolved\n' ;;
      *" trove://Infra/apps/build "*) printf '7\n' ;;
      *" trove://Infra/apps/meta/Description "*) printf 'Resolved description\n' ;;
      *" trove://Infra/apps/tester/UserName "*) printf 'tester@example.com\n' ;;
      *" trove://Infra/apps/secret "*) printf 'SECRET-FROM-TROVE-VALUE\n' ;;
      *" trove://Infra/asc/issuer "*) printf 'resolved-issuer-id\n' ;;
      *) printf 'resolved-default\n' ;;
    esac
    ;;
  *" show --json "*)
    if [ "$FAKE_TROVE_FAIL" = "show" ]; then
      printf 'FAKE_SECRET_KEY_MATERIAL\n' >&2
      printf 'FAKE_SECRET_KEY_MATERIAL\n'
      exit 1
    fi
    if [ "$FAKE_TROVE_MISSING_FIELD" = "1" ]; then
      printf '{"fields":{"About.KeyID":"fake-key"},"attachments":["AuthKey_967GQ99YDN.p8"]}\n'
      exit 0
    fi
    printf '{"fields":{"About.KeyID":"trove-key-id","About.IssuerID":"trove-issuer-id"},"attachments":["AuthKey_967GQ99YDN.p8"]}\n'
    ;;
  *" get file "*)
    if [ "$FAKE_TROVE_FAIL" = "get" ]; then
      printf 'FAKE_SECRET_KEY_MATERIAL\n' >&2
      exit 1
    fi
    out=""
    prev=""
    for arg in "$@"; do
      if [ "$prev" = "--out" ]; then out="$arg"; fi
      prev="$arg"
    done
    if [ -n "$out" ]; then
      printf 'FAKE-P8-CONTENT' > "$out"
    fi
    ;;
esac
`

type fakeTroveEnv struct {
	dir    string
	log    string
	script string
}

func setupFakeTrove(t *testing.T) fakeTroveEnv {
	t.Helper()
	oldwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	if err := os.Chdir(work); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldwd) })
	t.Setenv("HOME", work)
	for _, key := range []string{
		"ASC_KEY_ID", "ASC_ISSUER_ID", "ASC_KEY_FILE",
		"ASC_TROVE_VAULT", "ASC_TROVE_ENTRY", "ASC_TROVE_ATTACHMENT",
		"ASC_TROVE_ENV", "ASC_NO_TROVE", "TROVE_VAULT", "TROVE_SESSION",
	} {
		t.Setenv(key, "")
	}
	dir := filepath.Join(work, "bin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "trove")
	if err := os.WriteFile(script, []byte(fakeTroveScript), 0o755); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(work, "trove.log")
	t.Setenv("FAKE_TROVE_LOG", logPath)
	t.Setenv("PATH", dir)
	return fakeTroveEnv{dir: dir, log: logPath, script: script}
}

func writeTestFile(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestResolveCredentialsUsesTroveBeforeFlatEnv(t *testing.T) {
	work := setupFakeTrove(t)
	vault := writeTestFile(t, filepath.Join(filepath.Dir(work.dir), "vault.kdbx"), "not-a-real-vault")
	envFile := writeTestFile(t, filepath.Join(filepath.Dir(work.dir), ".env.trove.yaml"), "databases: {}\n")
	flatKey := writeTestFile(t, filepath.Join(filepath.Dir(work.dir), "flat.p8"), "FLAT")
	t.Setenv("TROVE_VAULT", vault)
	t.Setenv("ASC_KEY_ID", "flat-key-id")
	t.Setenv("ASC_ISSUER_ID", "flat-issuer-id")
	t.Setenv("ASC_KEY_FILE", flatKey)

	creds, err := ResolveCredentials(CredentialOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if creds.Source != "trove" || creds.KeyID != "trove-key-id" || creds.IssuerID != "trove-issuer-id" {
		t.Fatalf("wrong Trove credentials: %#v", creds)
	}
	raw, err := os.ReadFile(creds.KeyFile)
	if err != nil || string(raw) != "FAKE-P8-CONTENT" {
		t.Fatalf("wrong extracted key: %q err=%v", raw, err)
	}
	info, err := os.Stat(creds.KeyFile)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("key temp file mode: %v %v", info, err)
	}
	keyPath := creds.KeyFile
	dir := filepath.Dir(keyPath)
	logRaw, err := os.ReadFile(work.log)
	if err != nil {
		t.Fatal(err)
	}
	log := string(logRaw)
	for _, want := range []string{
		"--vault " + vault,
		"--env=" + envFile,
		"show --json " + defaultTroveEntry,
		"get file " + defaultTroveEntry + " --name " + defaultTroveAttachment + " --out " + keyPath,
	} {
		if !strings.Contains(log, want) {
			t.Fatalf("fake trove log missing %q:\n%s", want, log)
		}
	}
	creds.Cleanup()
	if _, err := os.Stat(keyPath); !os.IsNotExist(err) {
		t.Fatalf("temp key still exists after Cleanup: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("temp dir still exists after Cleanup: %v", err)
	}
}

func TestResolveCredentialsTrovePrecedenceAndNoTrove(t *testing.T) {
	work := setupFakeTrove(t)
	vaultA := writeTestFile(t, filepath.Join(filepath.Dir(work.dir), "a.kdbx"), "a")
	vaultB := writeTestFile(t, filepath.Join(filepath.Dir(work.dir), "b.kdbx"), "b")
	vaultC := writeTestFile(t, filepath.Join(filepath.Dir(work.dir), "c.kdbx"), "c")
	t.Setenv("TROVE_VAULT", vaultA)
	t.Setenv("ASC_TROVE_VAULT", vaultB)

	creds, err := ResolveCredentials(CredentialOptions{TroveVault: vaultC})
	if err != nil {
		t.Fatal(err)
	}
	creds.Cleanup()
	logRaw, _ := os.ReadFile(work.log)
	if !strings.Contains(string(logRaw), "--vault "+vaultC) {
		t.Fatalf("explicit --trove-vault did not win:\n%s", logRaw)
	}

	// ASC_TROVE_VAULT beats TROVE_VAULT when no flag is given.
	if err := os.Remove(work.log); err != nil {
		t.Fatal(err)
	}
	creds, err = ResolveCredentials(CredentialOptions{})
	if err != nil {
		t.Fatal(err)
	}
	creds.Cleanup()
	logRaw, _ = os.ReadFile(work.log)
	if !strings.Contains(string(logRaw), "--vault "+vaultB) {
		t.Fatalf("ASC_TROVE_VAULT did not beat TROVE_VAULT:\n%s", logRaw)
	}

	// --no-trove ignores Trove and uses the flat env.
	flatKey := writeTestFile(t, filepath.Join(filepath.Dir(work.dir), "flat.p8"), "FLAT")
	t.Setenv("ASC_KEY_ID", "flat-key-id")
	t.Setenv("ASC_ISSUER_ID", "flat-issuer-id")
	t.Setenv("ASC_KEY_FILE", flatKey)
	creds, err = ResolveCredentials(CredentialOptions{NoTrove: true})
	if err != nil {
		t.Fatal(err)
	}
	defer creds.Cleanup()
	if creds.Source != "env" || creds.KeyID != "flat-key-id" || creds.IssuerID != "flat-issuer-id" || creds.KeyFile != flatKey {
		t.Fatalf("--no-trove did not use flat env: %#v", creds)
	}
}

func TestResolveCredentialsFallsBackToFlatEnv(t *testing.T) {
	oldwd, _ := os.Getwd()
	work := t.TempDir()
	if err := os.Chdir(work); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldwd) })
	t.Setenv("HOME", work)
	for _, key := range []string{"TROVE_VAULT", "TROVE_SESSION", "ASC_TROVE_VAULT", "ASC_TROVE_ENTRY", "ASC_TROVE_ATTACHMENT", "ASC_TROVE_ENV", "ASC_NO_TROVE"} {
		t.Setenv(key, "")
	}
	// Empty PATH means no trove CLI and no ~/.env.trove.yaml detection.
	t.Setenv("PATH", t.TempDir())
	flatKey := writeTestFile(t, filepath.Join(work, "flat.p8"), "FLAT")
	t.Setenv("ASC_KEY_ID", "flat-key-id")
	t.Setenv("ASC_ISSUER_ID", "flat-issuer-id")
	t.Setenv("ASC_KEY_FILE", flatKey)

	creds, err := ResolveCredentials(CredentialOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if creds.Source != "env" || creds.KeyID != "flat-key-id" || creds.IssuerID != "flat-issuer-id" || creds.KeyFile != flatKey {
		t.Fatalf("fallback did not use flat env: %#v", creds)
	}

	// Missing flat vars should name the variables, not print any values.
	t.Setenv("ASC_ISSUER_ID", "")
	_, err = ResolveCredentials(CredentialOptions{})
	if err == nil || !strings.Contains(err.Error(), "ASC_ISSUER_ID") {
		t.Fatalf("expected missing ASC_ISSUER_ID error: %v", err)
	}
}

func TestResolveCredentialsTroveErrorsNeverLeakSecrets(t *testing.T) {
	work := setupFakeTrove(t)
	vault := writeTestFile(t, filepath.Join(filepath.Dir(work.dir), "vault.kdbx"), "vault")
	t.Setenv("TROVE_VAULT", vault)
	t.Setenv("FAKE_TROVE_FAIL", "show")
	_, err := ResolveCredentials(CredentialOptions{})
	if err == nil || !strings.Contains(err.Error(), "trove show failed") {
		t.Fatalf("expected trove show error: %v", err)
	}
	if strings.Contains(err.Error(), "FAKE_SECRET_KEY_MATERIAL") {
		t.Fatalf("error leaked trove stdout/secret: %v", err)
	}

	t.Setenv("FAKE_TROVE_FAIL", "")
	t.Setenv("FAKE_TROVE_MISSING_FIELD", "1")
	_, err = ResolveCredentials(CredentialOptions{})
	if err == nil || !strings.Contains(err.Error(), "About.IssuerID") {
		t.Fatalf("expected missing field error: %v", err)
	}
	if strings.Contains(err.Error(), "fake-key") {
		t.Fatalf("error leaked key id value: %v", err)
	}

	t.Setenv("FAKE_TROVE_MISSING_FIELD", "")
	t.Setenv("FAKE_TROVE_FAIL", "get")
	_, err = ResolveCredentials(CredentialOptions{})
	if err == nil || !strings.Contains(err.Error(), "trove get file failed") {
		t.Fatalf("expected trove get error: %v", err)
	}
	if strings.Contains(err.Error(), "FAKE_SECRET_KEY_MATERIAL") {
		t.Fatalf("error leaked trove secret: %v", err)
	}

	t.Setenv("FAKE_TROVE_FAIL", "")
	_, err = ResolveCredentials(CredentialOptions{TroveAttachment: "missing.p8"})
	if err == nil || !strings.Contains(err.Error(), "has no attachment missing.p8") {
		t.Fatalf("expected missing attachment error: %v", err)
	}
}

func TestResolveCredentialsTroveMissingCLI(t *testing.T) {
	oldwd, _ := os.Getwd()
	work := t.TempDir()
	if err := os.Chdir(work); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldwd) })
	t.Setenv("HOME", work)
	t.Setenv("PATH", t.TempDir())
	vault := writeTestFile(t, filepath.Join(work, "vault.kdbx"), "vault")
	t.Setenv("TROVE_VAULT", vault)
	_, err := ResolveCredentials(CredentialOptions{})
	if err == nil || !strings.Contains(err.Error(), "trove CLI was not found") {
		t.Fatalf("expected missing trove CLI error: %v", err)
	}
}

func TestYAMLScalarSourcesAndSecretMasking(t *testing.T) {
	work := setupFakeTrove(t)
	vault := writeTestFile(t, filepath.Join(filepath.Dir(work.dir), "vault.kdbx"), "vault")
	t.Setenv("TROVE_VAULT", vault)
	t.Setenv("TEST_APP_NAME", "Resolved App")
	t.Setenv("TEST_STORE_NAME", "Resolved Store")
	t.Setenv("TEST_VERSION", "1.0")
	t.Setenv("TEST_GROUP", "Resolved Group")
	t.Setenv("TEST_KEY_ID", "resolved-key-id")
	t.Setenv("TEST_METADATA", "Resolved copyright")
	configPath := writeTempConfig(t, `credentials:
  key_id: {env: TEST_KEY_ID}
  issuer_id: {trove: "Infra/asc/issuer"}
  key_file:
    trove:
      entry: "Infra/asc/key"
      attachment: "AuthKey_test.p8"
apps:
  x:
    name: {env: TEST_APP_NAME}
    bundle_id: {trove: "Infra/apps/bundle"}
    app_store_name: {env: TEST_STORE_NAME}
    versions:
      - version: {env: TEST_VERSION}
        attach_build:
          strategy: build_number
          build_number: {trove: "Infra/apps/build"}
        metadata:
          copyright: {env: TEST_METADATA}
          description: {trove: "Infra/apps/meta/Description"}
          secret_note: {trove: "Infra/apps/secret"}
    beta_groups:
      - name: {env: TEST_GROUP}
    testers:
      - email: {trove: "Infra/apps/tester/UserName"}
`)
	config, err := LoadConfigWithOptions(configPath, LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer config.Cleanup()
	app := config.Apps["x"]
	if app.Name != "Resolved App" || app.BundleID != "com.example.resolved" ||
		app.AppStoreName != "Resolved Store" || string(app.Versions[0].Version) != "1.0" ||
		string(app.Versions[0].AttachBuild.BuildNumber) != "7" ||
		app.BetaGroups[0].Name != "Resolved Group" ||
		app.Testers[0].Email != "tester@example.com" ||
		string(app.Versions[0].Metadata["copyright"]) != "Resolved copyright" ||
		string(app.Versions[0].Metadata["description"]) != "Resolved description" ||
		string(app.Versions[0].Metadata["secret_note"]) != "SECRET-FROM-TROVE-VALUE" {
		t.Fatalf("sources did not resolve every field: %#v", app)
	}
	if config.Credentials == nil || config.Credentials.KeyID != "resolved-key-id" ||
		config.Credentials.IssuerID != "resolved-issuer-id" ||
		config.Credentials.KeyFile == "" {
		t.Fatalf("credential sources did not resolve: %#v", config.Credentials)
	}
	raw, err := os.ReadFile(config.Credentials.KeyFile)
	if err != nil || string(raw) != "FAKE-P8-CONTENT" {
		t.Fatalf("credential attachment not materialized: %q err=%v", raw, err)
	}
	keyPath := config.Credentials.KeyFile
	creds, err := ResolveCredentials(CredentialOptions{}, config.Credentials)
	if err != nil {
		t.Fatal(err)
	}
	if creds.Source != "config" || creds.KeyID != "resolved-key-id" || creds.IssuerID != "resolved-issuer-id" || creds.KeyFile != keyPath {
		t.Fatalf("inline credentials not used: %#v", creds)
	}
	if _, err := NewClient(creds); err != nil {
		t.Fatalf("inline credentials did not build a client: %v", err)
	}

	// Build a plan against matching live state; the Trove-sourced metadata
	// secret must be masked in formatted plan output.
	fake := newFakeClient()
	fake.addApp("app-1", "Resolved Store", "com.example.resolved", "")
	fake.addVersion("version-1", "app-1", "1.0", "IOS", "PREPARE_FOR_SUBMISSION")
	fake.addBuild("build-7", "7", "0.30.0", "VALID", "2026-01-07T00:00:00Z")
	fake.attached["version-1"] = "build-7"
	fake.groups = append(fake.groups, map[string]any{
		"id": "group-1", "type": "betaGroups",
		"attributes": map[string]any{"name": "Resolved Group", "isInternalGroup": true, "hasAccessToAllBuilds": true},
	})
	fake.testers = append(fake.testers, map[string]any{
		"id": "tester-1", "type": "betaTesters",
		"attributes": map[string]any{"email": "tester@example.com", "state": "INSTALLED"},
	})
	fake.groupTesters["group-1"] = []string{"tester-1"}
	plan := buildPlan(config, "x", fake)
	if plan.Blocked() {
		t.Fatalf("unexpected blocked plan:\n%s", formatPlan(plan))
	}
	formatted := formatPlan(plan)
	if strings.Contains(formatted, "SECRET-FROM-TROVE-VALUE") {
		t.Fatalf("secret from Trove leaked into plan output:\n%s", formatted)
	}
	if !strings.Contains(formatted, "[redacted]") {
		t.Fatalf("expected redacted marker in plan output:\n%s", formatted)
	}
	if strings.Contains(formatted, "tester@example.com") {
		t.Fatalf("env/trove-sourced tester email leaked into plan output:\n%s", formatted)
	}
	// Cleanup must remove the materialized attachment temp directory.
	config.Cleanup()
	if _, err := os.Stat(keyPath); !os.IsNotExist(err) {
		t.Fatalf("attachment temp key remained after config cleanup: %v", err)
	}
}

func TestYAMLTroveSourceRequiresVaultAndDoesNotLeak(t *testing.T) {
	work := setupFakeTrove(t)
	t.Setenv("TROVE_VAULT", "")
	secret := "VERY-SECRET-VALUE"
	t.Setenv("FAKE_TROVE_FAIL", "show")
	configPath := writeTempConfig(t, `apps:
  x:
    name: X
    bundle_id: b
    metadata:
      description: {trove: "Infra/secret"}
`)
	_, err := LoadConfigWithOptions(configPath, LoadOptions{})
	if err == nil || !strings.Contains(err.Error(), "requires a vault path") {
		t.Fatalf("expected vault requirement error: %v", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("error leaked secret: %v", err)
	}
	_ = work
}
