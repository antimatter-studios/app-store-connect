package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// LoadOptions carries Trove lookup settings used while resolving {trove: ...}
// values in the config file.
type LoadOptions struct {
	TroveVault string
	TroveEnv   string
}

type loadState struct {
	options  LoadOptions
	cleanups []func()
	masks    []string
}

func (s *loadState) addMask(value string) {
	if value != "" {
		s.masks = append(s.masks, value)
	}
}

func (s *loadState) cleanup() {
	for i := len(s.cleanups) - 1; i >= 0; i-- {
		s.cleanups[i]()
	}
	s.cleanups = nil
}

func (s *loadState) troveVault() string {
	return firstNonEmpty(s.options.TroveVault, os.Getenv("ASC_TROVE_VAULT"), os.Getenv("TROVE_VAULT"))
}

func (s *loadState) troveSetup() (string, string, error) {
	vault := s.troveVault()
	if vault == "" {
		return "", "", fmt.Errorf("Trove reference requires a vault path (use --trove-vault, ASC_TROVE_VAULT or TROVE_VAULT)")
	}
	if info, err := os.Stat(vault); err != nil || info.IsDir() {
		return "", "", fmt.Errorf("Trove vault %s is not readable", vault)
	}
	trovePath, err := exec.LookPath("trove")
	if err != nil {
		return "", "", fmt.Errorf("Trove reference requires the trove CLI on PATH")
	}
	envFile, err := findTroveEnvFile(vault, s.options.TroveEnv)
	if err != nil {
		return "", "", err
	}
	if envFile != "" {
		if absolute, err := filepath.Abs(envFile); err == nil {
			envFile = absolute
		}
	}
	return trovePath, envFile, nil
}

func (s *loadState) resolveEnvSource(name string) (string, error) {
	value, ok := os.LookupEnv(name)
	if !ok || value == "" {
		return "", fmt.Errorf("config references unset environment variable %s", name)
	}
	s.addMask(value)
	return value, nil
}

func (s *loadState) resolveTroveSource(ref string) (string, error) {
	trovePath, envFile, err := s.troveSetup()
	if err != nil {
		return "", err
	}
	url := ref
	if !strings.HasPrefix(url, "trove://") {
		url = "trove://" + strings.TrimPrefix(url, "/")
	}
	vault := s.troveVault()
	out, err := runTrove(trovePath, troveArgs(vault, envFile, "resolve", url)...)
	if err != nil {
		return "", fmt.Errorf("trove resolve failed for %s: %w", ref, err)
	}
	value := strings.TrimRight(string(out), "\r\n")
	if value == "" {
		return "", fmt.Errorf("trove resolve returned an empty value for %s", ref)
	}
	s.addMask(value)
	return value, nil
}

func (s *loadState) resolveTroveFileSource(entry, attachment string) (string, error) {
	trovePath, envFile, err := s.troveSetup()
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "asc-trove-value-*")
	if err != nil {
		return "", fmt.Errorf("cannot create private temp directory for the Trove attachment")
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	s.cleanups = append(s.cleanups, cleanup)
	if err := os.Chmod(dir, 0o700); err != nil {
		cleanup()
		return "", fmt.Errorf("cannot secure temp directory for the Trove attachment")
	}
	name := filepath.Base(attachment)
	if name == "" || name == "." || name == string(filepath.Separator) {
		cleanup()
		return "", fmt.Errorf("Trove attachment name must not be empty")
	}
	path := filepath.Join(dir, name)
	vault := s.troveVault()
	if _, err := runTrove(trovePath, troveArgs(vault, envFile, "get", "file", entry, "--name", attachment, "--out", path)...); err != nil {
		return "", fmt.Errorf("trove get file failed for %s: %w", entry, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return "", fmt.Errorf("Trove entry %s has no readable attachment %s", entry, attachment)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		cleanup()
		return "", fmt.Errorf("cannot secure the Trove attachment")
	}
	return path, nil
}

// resolveSourceNode converts a one-key mapping node {env: KEY} or {trove: ...}
// into a scalar string node, resolving the value in-process.
func (s *loadState) resolveSourceNode(node *yaml.Node) (bool, error) {
	if node.Kind != yaml.MappingNode || len(node.Content) != 2 {
		return false, nil
	}
	key := node.Content[0]
	value := node.Content[1]
	if key.Kind != yaml.ScalarNode || value == nil {
		return false, nil
	}
	switch key.Value {
	case "env":
		if value.Kind != yaml.ScalarNode || value.Tag != "!!str" || strings.TrimSpace(value.Value) == "" {
			return false, fmt.Errorf("env source must look like {env: ENV_KEY}")
		}
		resolved, err := s.resolveEnvSource(value.Value)
		if err != nil {
			return false, err
		}
		setScalarNode(node, resolved)
		return true, nil
	case "trove":
		switch value.Kind {
		case yaml.ScalarNode:
			if value.Tag != "!!str" || strings.TrimSpace(value.Value) == "" {
				return false, fmt.Errorf("trove source must be a path string or mapping with entry and optional field/attachment")
			}
			resolved, err := s.resolveTroveSource(value.Value)
			if err != nil {
				return false, err
			}
			setScalarNode(node, resolved)
			return true, nil
		case yaml.MappingNode:
			var entry, field, attachment string
			seen := map[string]bool{}
			recognized := false
			for i := 0; i+1 < len(value.Content); i += 2 {
				k, v := value.Content[i], value.Content[i+1]
				if k.Kind != yaml.ScalarNode || v.Kind != yaml.ScalarNode || v.Tag != "!!str" {
					return false, nil
				}
				switch k.Value {
				case "entry":
					entry = v.Value
					recognized = true
				case "field":
					field = v.Value
					recognized = true
				case "attachment":
					attachment = v.Value
					recognized = true
				default:
					if recognized {
						return false, fmt.Errorf("trove source mapping has unknown key %q (allowed: entry, field, attachment)", k.Value)
					}
					// Not a Trove source mapping (for example an app keyed
					// "trove" with its own fields): visit normally.
					return false, nil
				}
				if seen[k.Value] {
					return false, fmt.Errorf("trove source mapping repeats key %q", k.Value)
				}
				seen[k.Value] = true
			}
			if strings.TrimSpace(entry) == "" {
				return false, fmt.Errorf("trove source mapping requires entry")
			}
			if field != "" && attachment != "" {
				return false, fmt.Errorf("trove source mapping cannot use both field and attachment")
			}
			var resolved string
			var err error
			if attachment != "" {
				resolved, err = s.resolveTroveFileSource(entry, attachment)
			} else {
				ref := entry
				if field != "" {
					ref = strings.TrimSuffix(entry, "/") + "/" + field
				}
				resolved, err = s.resolveTroveSource(ref)
			}
			if err != nil {
				return false, err
			}
			setScalarNode(node, resolved)
			return true, nil
		default:
			return false, fmt.Errorf("trove source must be a path string or mapping with entry and optional field/attachment")
		}
	default:
		return false, nil
	}
}

func setScalarNode(node *yaml.Node, value string) {
	node.Kind = yaml.ScalarNode
	node.Tag = "!!str"
	node.Value = value
	node.Content = nil
	node.Style = 0
}
