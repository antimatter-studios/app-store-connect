package main

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"
)

// Manual pages live in docs/manual/*.md and are embedded into the binary.
// To update built-in help, edit those Markdown files and rebuild asc.
//
//go:embed docs/manual/*.md
var manualFS embed.FS

// HelpTopicNames returns every embedded topic name (Markdown filename without
// .md), sorted alphabetically.
func HelpTopicNames() []string {
	entries, err := fs.ReadDir(manualFS, "docs/manual")
	if err != nil {
		return nil
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		names = append(names, strings.TrimSuffix(entry.Name(), ".md"))
	}
	sort.Strings(names)
	return names
}

func helpTopic(fsPath string) (title, body string, err error) {
	raw, err := manualFS.ReadFile("docs/manual/" + fsPath + ".md")
	if err != nil {
		return "", "", err
	}
	text := strings.TrimSpace(string(raw))
	title = fsPath
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "# ") {
			title = strings.TrimSpace(strings.TrimPrefix(line, "# "))
			break
		}
	}
	return title, text + "\n", nil
}

// HelpIndex renders the topic listing printed by `asc help`.
func HelpIndex() string {
	var builder strings.Builder
	builder.WriteString("asc embedded manual — App Store Connect tasks and fields\n\n")
	builder.WriteString("Usage:\n  asc help             list these topics\n")
	builder.WriteString("  asc help <topic>      read a topic\n\n")
	builder.WriteString("Topics:\n")
	names := HelpTopicNames()
	width := 0
	for _, name := range names {
		if len(name) > width {
			width = len(name)
		}
	}
	for _, name := range names {
		title, _, err := helpTopic(name)
		if err != nil {
			title = ""
		}
		builder.WriteString(fmt.Sprintf("  %-*s  %s\n", width, name, title))
	}
	builder.WriteString("\nPlan/status manual steps point to a topic, e.g. `asc help metadata`.\n")
	return builder.String()
}

// HelpTopicText renders one embedded topic, or a clear unknown-topic error
// listing the available topics.
func HelpTopicText(name string) (string, bool) {
	if name == "" {
		return HelpIndex(), true
	}
	if strings.ContainsAny(name, `/\`) || strings.HasPrefix(name, ".") {
		return "", false
	}
	_, body, err := helpTopic(name)
	if err != nil {
		return "", false
	}
	return body, true
}

func runHelp(args []string) int {
	if len(args) > 1 {
		fmt.Fprintln(os.Stderr, "asc: usage: asc help [topic]")
		return 2
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprint(os.Stderr, HelpIndex())
		return 0
	}
	topic := ""
	if len(args) == 1 {
		topic = args[0]
	}
	text, ok := HelpTopicText(topic)
	if !ok {
		fmt.Fprintf(os.Stderr, "asc: unknown help topic %q\n\n%s", topic, HelpIndex())
		return 1
	}
	fmt.Print(text)
	return 0
}
