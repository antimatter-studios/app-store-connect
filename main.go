package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// version is set with -ldflags at release time.
var version = "dev"

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(value string) error {
	*s = append(*s, value)
	return nil
}

func usage() {
	fmt.Fprintf(os.Stderr, `asc %s - declarative App Store Connect configuration

Usage:
  asc status [--config PATH] [--app SELECTOR]...
  asc plan   [--config PATH] [--app SELECTOR]...
  asc export [--config PATH] [--app SELECTOR]... [--output PATH]
  asc apply  [--config PATH] [--app SELECTOR]...
  asc help [topic]   read the embedded App Store Connect manual

Commands:
  status, plan  read-only plan/diff (automated changes + manual steps)
  export        print current state in the same YAML config format
  apply         apply automated changes explicitly, then verify
  help          list manual topics or read one (e.g. asc help metadata)

Options:
  --config PATH            config file (default: ASC_CONFIG or app-store-connect.yaml)
  --app VALUE              select app by key, name, bundle ID or App Store name; repeatable
  --output PATH            with export, write YAML to PATH instead of stdout
  --trove-vault PATH       resolve ASC credentials from this Trove vault (offline)
  --trove-entry PATH       Trove entry path (default Apple/AppStoreConnectAPI/AuthKey_967GQ99YDN.p8)
  --trove-attachment NAME  Trove attachment name (default AuthKey_967GQ99YDN.p8)
  --trove-env PATH         Trove --env file (default: detected .env.trove.yaml)
  --no-trove               skip Trove and use flat ASC_KEY_ID/ASC_ISSUER_ID/ASC_KEY_FILE
  --wait-build NUMBER      wait for this build to reach VALID before plan/apply/export
  --wait-timeout DURATION  timeout for --wait-build (Go duration, default 30m)

Credentials: Trove is used when configured/available (--trove-vault,
ASC_TROVE_VAULT, TROVE_VAULT, .env.trove.yaml with trove on PATH), otherwise
flat ASC_KEY_ID / ASC_ISSUER_ID / ASC_KEY_FILE. Secrets are never printed.
`, version)
}

func defaultConfigPath() string {
	if value := os.Getenv("ASC_CONFIG"); value != "" {
		return value
	}
	return "app-store-connect.yaml"
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		usage()
		return 2
	}
	command := args[0]
	if command == "help" {
		return runHelp(args[1:])
	}
	if command == "-h" || command == "--help" {
		usage()
		return 0
	}
	if command == "version" || command == "--version" {
		fmt.Println("asc " + version)
		return 0
	}
	switch command {
	case "status", "plan", "export", "apply":
	default:
		fmt.Fprintf(os.Stderr, "asc: unknown command %q\n\n", command)
		usage()
		return 2
	}
	configPath := defaultConfigPath()
	outputPath := ""
	var selectors stringList
	var credOptions CredentialOptions
	waitBuild := ""
	waitTimeout := 30 * time.Minute
	rest := args[1:]
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		switch {
		case arg == "--config":
			if i+1 >= len(rest) {
				fmt.Fprintln(os.Stderr, "asc: --config needs a path")
				return 2
			}
			i++
			configPath = rest[i]
		case strings.HasPrefix(arg, "--config="):
			configPath = strings.TrimPrefix(arg, "--config=")
		case arg == "--app":
			if i+1 >= len(rest) {
				fmt.Fprintln(os.Stderr, "asc: --app needs a selector")
				return 2
			}
			i++
			selectors = append(selectors, rest[i])
		case strings.HasPrefix(arg, "--app="):
			selectors = append(selectors, strings.TrimPrefix(arg, "--app="))
		case arg == "--output":
			if i+1 >= len(rest) {
				fmt.Fprintln(os.Stderr, "asc: --output needs a path")
				return 2
			}
			i++
			outputPath = rest[i]
		case strings.HasPrefix(arg, "--output="):
			outputPath = strings.TrimPrefix(arg, "--output=")
		case arg == "--trove-vault":
			if i+1 >= len(rest) {
				fmt.Fprintln(os.Stderr, "asc: --trove-vault needs a path")
				return 2
			}
			i++
			credOptions.TroveVault = rest[i]
		case strings.HasPrefix(arg, "--trove-vault="):
			credOptions.TroveVault = strings.TrimPrefix(arg, "--trove-vault=")
		case arg == "--trove-entry":
			if i+1 >= len(rest) {
				fmt.Fprintln(os.Stderr, "asc: --trove-entry needs a path")
				return 2
			}
			i++
			credOptions.TroveEntry = rest[i]
		case strings.HasPrefix(arg, "--trove-entry="):
			credOptions.TroveEntry = strings.TrimPrefix(arg, "--trove-entry=")
		case arg == "--trove-attachment":
			if i+1 >= len(rest) {
				fmt.Fprintln(os.Stderr, "asc: --trove-attachment needs a name")
				return 2
			}
			i++
			credOptions.TroveAttachment = rest[i]
		case strings.HasPrefix(arg, "--trove-attachment="):
			credOptions.TroveAttachment = strings.TrimPrefix(arg, "--trove-attachment=")
		case arg == "--trove-env":
			if i+1 >= len(rest) {
				fmt.Fprintln(os.Stderr, "asc: --trove-env needs a path")
				return 2
			}
			i++
			credOptions.TroveEnv = rest[i]
		case strings.HasPrefix(arg, "--trove-env="):
			credOptions.TroveEnv = strings.TrimPrefix(arg, "--trove-env=")
		case arg == "--no-trove":
			credOptions.NoTrove = true
		case arg == "--wait-build":
			if i+1 >= len(rest) {
				fmt.Fprintln(os.Stderr, "asc: --wait-build needs a build number")
				return 2
			}
			i++
			waitBuild = rest[i]
		case strings.HasPrefix(arg, "--wait-build="):
			waitBuild = strings.TrimPrefix(arg, "--wait-build=")
		case arg == "--wait-timeout":
			if i+1 >= len(rest) {
				fmt.Fprintln(os.Stderr, "asc: --wait-timeout needs a duration")
				return 2
			}
			i++
			parsed, parseErr := time.ParseDuration(rest[i])
			if parseErr != nil || parsed <= 0 {
				fmt.Fprintln(os.Stderr, "asc: --wait-timeout must be a positive duration like 30m")
				return 2
			}
			waitTimeout = parsed
		case strings.HasPrefix(arg, "--wait-timeout="):
			parsed, parseErr := time.ParseDuration(strings.TrimPrefix(arg, "--wait-timeout="))
			if parseErr != nil || parsed <= 0 {
				fmt.Fprintln(os.Stderr, "asc: --wait-timeout must be a positive duration like 30m")
				return 2
			}
			waitTimeout = parsed
		case arg == "-h" || arg == "--help":
			usage()
			return 0
		default:
			fmt.Fprintf(os.Stderr, "asc: unknown argument %q\n", arg)
			return 2
		}
	}
	if outputPath != "" && command != "export" {
		fmt.Fprintln(os.Stderr, "asc: --output is only valid with export")
		return 2
	}
	config, err := LoadConfigWithOptions(configPath, LoadOptions{
		TroveVault: credOptions.TroveVault,
		TroveEnv:   credOptions.TroveEnv,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "asc: %v\n", err)
		return 1
	}
	defer config.Cleanup()
	keys, err := SelectApps(config, selectors)
	if err != nil {
		fmt.Fprintf(os.Stderr, "asc: %v\n", err)
		return 1
	}
	credentials, err := ResolveCredentials(credOptions, config.Credentials)
	if err != nil {
		fmt.Fprintf(os.Stderr, "asc: %v\n", err)
		return 1
	}
	defer credentials.Cleanup()
	client, err := NewClient(credentials)
	if err != nil {
		fmt.Fprintf(os.Stderr, "asc: %v\n", err)
		return 1
	}
	if waitBuild != "" {
		if _, err := strconv.Atoi(waitBuild); err != nil {
			fmt.Fprintln(os.Stderr, "asc: --wait-build must be a build number")
			return 2
		}
		for _, key := range keys {
			app := config.Apps[key]
			apps, err := listApps(client, app.BundleID)
			if err != nil {
				fmt.Fprintf(os.Stderr, "asc: %v\n", err)
				return 1
			}
			if len(apps) != 1 {
				fmt.Fprintf(os.Stderr, "asc: app %s not found uniquely while waiting for build %s\n", app.BundleID, waitBuild)
				return 1
			}
			if err := waitForBuild(client, idOf(apps[0]), waitBuild, waitTimeout, time.Sleep); err != nil {
				fmt.Fprintf(os.Stderr, "asc: %v\n", err)
				return 1
			}
		}
	}
	if command == "export" {
		file, warnings, err := ExportState(config, keys, client)
		for _, warning := range warnings {
			fmt.Fprintln(os.Stderr, "asc: warning: "+warning)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "asc: %v\n", err)
			return 1
		}
		text, err := dumpConfig(file)
		if err != nil {
			fmt.Fprintf(os.Stderr, "asc: %v\n", err)
			return 1
		}
		if outputPath != "" {
			if err := os.WriteFile(outputPath, []byte(text), 0o644); err != nil {
				fmt.Fprintf(os.Stderr, "asc: cannot write %s: %v\n", outputPath, err)
				return 1
			}
			fmt.Fprintf(os.Stderr, "wrote %s\n", outputPath)
		} else {
			fmt.Print(text)
		}
		return 0
	}
	plans := make([]*Plan, 0, len(keys))
	for _, key := range keys {
		plans = append(plans, buildPlan(config, key, client))
	}
	for index, plan := range plans {
		if index > 0 {
			fmt.Println()
		}
		fmt.Println(formatPlan(plan))
	}
	if command == "apply" {
		failed := false
		for _, plan := range plans {
			if plan.Blocked() {
				failed = true
				continue
			}
			if plan.Changes() == 0 {
				continue
			}
			if err := applyPlan(plan, client); err != nil {
				fmt.Fprintf(os.Stderr, "asc: apply failed: %v\n", err)
				failed = true
			}
		}
		if failed {
			return 1
		}
		fmt.Println("\nApplied automated changes. Verifying state:")
		verified := true
		for _, key := range keys {
			plan := buildPlan(config, key, client)
			fmt.Println(formatPlan(plan))
			if plan.Blocked() || plan.Changes() > 0 {
				verified = false
			}
		}
		if !verified {
			return 1
		}
		return 0
	}
	for _, plan := range plans {
		if plan.Blocked() {
			return 1
		}
	}
	return 0
}
