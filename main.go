package main

import (
	"fmt"
	"os"
	"strings"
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
  --config PATH  config file (default: ASC_CONFIG or app-store-connect.yaml)
  --app VALUE    select app by key, name, bundle ID or App Store name; repeatable
  --output PATH  with export, write YAML to PATH instead of stdout

Credentials come from ASC_KEY_ID, ASC_ISSUER_ID and ASC_KEY_FILE (or Trove
lookup exported to those variables); secrets are never printed.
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
	config, err := LoadConfig(configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "asc: %v\n", err)
		return 1
	}
	keys, err := SelectApps(config, selectors)
	if err != nil {
		fmt.Fprintf(os.Stderr, "asc: %v\n", err)
		return 1
	}
	client, err := NewClientFromEnv()
	if err != nil {
		fmt.Fprintf(os.Stderr, "asc: %v\n", err)
		return 1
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
