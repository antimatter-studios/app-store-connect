package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeClient struct {
	apps          []map[string]any
	versions      []map[string]any
	builds        []map[string]any
	attached      map[string]string // version id -> build id
	groups        []map[string]any
	groupTesters  map[string][]string
	testers       []map[string]any
	versionLocale map[string]any
	appInfoLocale map[string]any
	calls         []string
	nextID        int
	appInfoState  string
}

func newFakeClient() *fakeClient {
	return &fakeClient{
		attached:      map[string]string{},
		groupTesters:  map[string][]string{},
		versionLocale: map[string]any{},
		appInfoLocale: map[string]any{},
		appInfoState:  "PREPARE_FOR_SUBMISSION",
	}
}

func cloneMap(m map[string]any) map[string]any {
	raw, _ := json.Marshal(m)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

func (f *fakeClient) addApp(id, name, bundleID, sku string) {
	f.apps = append(f.apps, map[string]any{
		"id": id, "type": "apps",
		"attributes": map[string]any{"name": name, "bundleId": bundleID, "sku": sku, "primaryLocale": "en-US"},
	})
}

func (f *fakeClient) addBuild(id, number, marketing, state, uploaded string) {
	f.builds = append(f.builds, map[string]any{
		"id": id, "type": "builds",
		"attributes": map[string]any{
			"version": number, "processingState": state, "uploadedDate": uploaded, "expired": false,
		},
		"relationships": map[string]any{
			"preReleaseVersion": map[string]any{"data": map[string]any{"type": "preReleaseVersions", "id": "pre-" + marketing}},
		},
		"_marketing": marketing,
	})
}

func (f *fakeClient) addVersion(id, appID, version, platform, state string) {
	f.versions = append(f.versions, map[string]any{
		"id": id, "type": "appStoreVersions",
		"attributes": map[string]any{
			"versionString": version, "platform": platform, "appStoreState": state, "releaseType": "MANUAL", "copyright": "",
		},
		"relationships": map[string]any{"app": map[string]any{"data": map[string]any{"type": "apps", "id": appID}}},
	})
}

func (f *fakeClient) buildJSON(id string) map[string]any {
	for _, b := range f.builds {
		if idOf(b) == id {
			out := cloneMap(b)
			delete(out, "_marketing")
			return out
		}
	}
	return nil
}

func (f *fakeClient) buildIncluded() []any {
	seen := map[string]bool{}
	var included []any
	for _, b := range f.builds {
		marketing := asString(b["_marketing"])
		if seen[marketing] {
			continue
		}
		seen[marketing] = true
		included = append(included, map[string]any{
			"id": "pre-" + marketing, "type": "preReleaseVersions",
			"attributes": map[string]any{"version": marketing, "platform": "IOS"},
		})
	}
	return included
}

func (f *fakeClient) Do(method, path string, body any) (map[string]any, error) {
	u, err := url.Parse("https://example.test/" + strings.TrimPrefix(path, "/"))
	if err != nil {
		return nil, err
	}
	p := u.Path
	q := u.Query()
	f.calls = append(f.calls, method+" "+p)
	if method == "DELETE" || strings.Contains(p, "reviewSubmission") {
		return nil, fmt.Errorf("forbidden call in test: %s %s", method, p)
	}
	switch {
	case method == "GET" && p == "/v1/apps":
		var data []any
		for _, app := range f.apps {
			if asString(attrs(app)["bundleId"]) == q.Get("filter[bundleId]") {
				data = append(data, cloneMap(app))
			}
		}
		return map[string]any{"data": data}, nil

	case method == "GET" && strings.HasPrefix(p, "/v1/apps/") && strings.HasSuffix(p, "/appStoreVersions"):
		appID := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/apps/"), "/appStoreVersions")
		var data []any
		for _, v := range f.versions {
			a := attrs(v)
			rel := asMap(asMap(v["relationships"])["app"])
			versionAppID := idOf(asMap(rel["data"]))
			if versionAppID == appID && asString(a["platform"]) == q.Get("filter[platform]") &&
				asString(a["versionString"]) == q.Get("filter[versionString]") {
				data = append(data, cloneMap(v))
			}
		}
		return map[string]any{"data": data}, nil

	case method == "POST" && p == "/v1/appStoreVersions":
		m := asMap(body)
		data := asMap(m["data"])
		a := asMap(data["attributes"])
		rel := asMap(asMap(data["relationships"])["app"])
		appID := idOf(asMap(rel["data"]))
		f.nextID++
		id := fmt.Sprintf("version-%d", f.nextID)
		f.addVersion(id, appID, asString(a["versionString"]), asString(a["platform"]), "PREPARE_FOR_SUBMISSION")
		f.versions[len(f.versions)-1]["attributes"].(map[string]any)["releaseType"] = asString(a["releaseType"])
		return map[string]any{"data": cloneMap(f.versions[len(f.versions)-1])}, nil

	case method == "GET" && strings.HasPrefix(p, "/v1/appStoreVersions/") && strings.HasSuffix(p, "/build"):
		id := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/appStoreVersions/"), "/build")
		buildID := f.attached[id]
		if buildID == "" {
			return map[string]any{"data": nil}, nil
		}
		return map[string]any{"data": f.buildJSON(buildID), "included": f.buildIncluded()}, nil

	case method == "PATCH" && strings.HasPrefix(p, "/v1/appStoreVersions/") && strings.HasSuffix(p, "/relationships/build"):
		id := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/appStoreVersions/"), "/relationships/build")
		m := asMap(body)
		buildID := idOf(asMap(asMap(m["data"])))
		f.attached[id] = buildID
		return map[string]any{}, nil

	case method == "GET" && p == "/v1/builds":
		var data []any
		marketingFilter := q.Get("filter[preReleaseVersion.version]")
		for _, b := range f.builds {
			if marketingFilter != "" && asString(b["_marketing"]) != marketingFilter {
				continue
			}
			data = append(data, f.buildJSON(idOf(b)))
		}
		return map[string]any{"data": data, "included": f.buildIncluded()}, nil

	case method == "GET" && p == "/v1/betaGroups":
		var data []any
		for _, g := range f.groups {
			data = append(data, cloneMap(g))
		}
		return map[string]any{"data": data}, nil

	case method == "POST" && p == "/v1/betaGroups":
		m := asMap(body)
		data := asMap(m["data"])
		a := asMap(data["attributes"])
		f.nextID++
		id := fmt.Sprintf("group-%d", f.nextID)
		group := map[string]any{
			"id": id, "type": "betaGroups",
			"attributes": map[string]any{
				"name": asString(a["name"]), "isInternalGroup": asBool(a["isInternalGroup"]),
				// Exercises the follow-up PATCH for hasAccessToAllBuilds.
				"hasAccessToAllBuilds": false,
			},
		}
		f.groups = append(f.groups, group)
		return map[string]any{"data": cloneMap(group)}, nil

	case method == "PATCH" && strings.HasPrefix(p, "/v1/betaGroups/") && !strings.Contains(p, "/relationships/"):
		id := strings.TrimPrefix(p, "/v1/betaGroups/")
		m := asMap(body)
		a := asMap(asMap(m["data"])["attributes"])
		for _, g := range f.groups {
			if idOf(g) == id {
				for k, v := range a {
					attrs(g)[k] = v
				}
				return map[string]any{"data": cloneMap(g)}, nil
			}
		}
		return nil, &APIError{Status: 404, Message: "group not found"}

	case method == "GET" && strings.HasPrefix(p, "/v1/betaGroups/") && strings.HasSuffix(p, "/betaTesters"):
		id := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/betaGroups/"), "/betaTesters")
		var data []any
		for _, testerID := range f.groupTesters[id] {
			for _, tester := range f.testers {
				if idOf(tester) == testerID {
					data = append(data, cloneMap(tester))
				}
			}
		}
		return map[string]any{"data": data}, nil

	case method == "POST" && strings.HasPrefix(p, "/v1/betaGroups/") && strings.HasSuffix(p, "/relationships/betaTesters"):
		id := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/betaGroups/"), "/relationships/betaTesters")
		m := asMap(body)
		for _, raw := range asList(m["data"]) {
			testerID := idOf(asMap(raw))
			found := false
			for _, existing := range f.groupTesters[id] {
				if existing == testerID {
					found = true
				}
			}
			if !found {
				f.groupTesters[id] = append(f.groupTesters[id], testerID)
			}
		}
		return map[string]any{}, nil

	case method == "GET" && p == "/v1/betaTesters":
		var data []any
		for _, tester := range f.testers {
			if strings.EqualFold(asString(attrs(tester)["email"]), q.Get("filter[email]")) {
				data = append(data, cloneMap(tester))
			}
		}
		return map[string]any{"data": data}, nil

	case method == "POST" && p == "/v1/betaTesters":
		m := asMap(body)
		data := asMap(m["data"])
		a := asMap(data["attributes"])
		f.nextID++
		id := fmt.Sprintf("tester-%d", f.nextID)
		tester := map[string]any{
			"id": id, "type": "betaTesters",
			"attributes": map[string]any{
				"email": asString(a["email"]), "firstName": asString(a["firstName"]),
				"lastName": asString(a["lastName"]), "state": "INVITED",
			},
		}
		f.testers = append(f.testers, tester)
		if rels := asMap(data["relationships"]); rels != nil {
			if groups := asMap(rels["betaGroups"]); groups != nil {
				for _, raw := range asList(groups["data"]) {
					groupID := idOf(asMap(raw))
					f.groupTesters[groupID] = append(f.groupTesters[groupID], id)
				}
			}
		}
		return map[string]any{"data": cloneMap(tester)}, nil

	case method == "PATCH" && strings.HasPrefix(p, "/v1/betaTesters/"):
		id := strings.TrimPrefix(p, "/v1/betaTesters/")
		m := asMap(body)
		a := asMap(asMap(m["data"])["attributes"])
		for _, tester := range f.testers {
			if idOf(tester) == id {
				for k, v := range a {
					attrs(tester)[k] = v
				}
				return map[string]any{"data": cloneMap(tester)}, nil
			}
		}
		return nil, &APIError{Status: 404, Message: "tester not found"}

	case method == "GET" && strings.HasSuffix(p, "/appStoreVersionLocalizations"):
		if len(f.versionLocale) == 0 {
			return map[string]any{"data": []any{}}, nil
		}
		return map[string]any{"data": []any{map[string]any{"id": "loc-1", "type": "appStoreVersionLocalizations", "attributes": f.versionLocale}}}, nil

	case method == "GET" && p == "/v1/apps/app-1/appInfos" || strings.HasPrefix(p, "/v1/apps/") && strings.HasSuffix(p, "/appInfos"):
		return map[string]any{"data": []any{map[string]any{
			"id": "info-1", "type": "appInfos", "attributes": map[string]any{"appStoreState": f.appInfoState},
		}}}, nil

	case method == "GET" && strings.HasSuffix(p, "/appInfoLocalizations"):
		if len(f.appInfoLocale) == 0 {
			return map[string]any{"data": []any{}}, nil
		}
		return map[string]any{"data": []any{map[string]any{"id": "apploc-1", "type": "appInfoLocalizations", "attributes": f.appInfoLocale}}}, nil
	}
	return nil, fmt.Errorf("unhandled fake route: %s %s", method, p)
}

func (f *fakeClient) count(method string) int {
	count := 0
	for _, call := range f.calls {
		if strings.HasPrefix(call, method+" ") {
			count++
		}
	}
	return count
}

func assertManualHelpTopics(t *testing.T, plan *Plan) {
	t.Helper()
	names := map[string]bool{}
	for _, name := range HelpTopicNames() {
		names[name] = true
	}
	for _, step := range plan.Manual {
		if step.HelpTopic == "" {
			t.Fatalf("manual step %q has no help topic", step.Resource)
		}
		if !names[step.HelpTopic] {
			t.Fatalf("manual step %q references missing help topic %q", step.Resource, step.HelpTopic)
		}
	}
}

func writeTempConfig(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "app-store-connect.yaml")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func multiAppYAML() string {
	return `apps:
  trove:
    name: Trove Password Manager
    bundle_id: com.antimatterstudios.trove
    app_store_name: Trove
    sku: trove-password-manager
    versions:
      - version: "1.0"
        platform: IOS
        release_type: MANUAL
        attach_build:
          strategy: build_number
          marketing_version: "0.30.0"
          build_number: "4"
        metadata:
          copyright: "2026 Antimatter Studios"
          description: "A vault manager"
          privacy_policy_url: "https://example.com/privacy"
          custom_note: "keep me manual"
    beta_groups:
      - name: Me
        is_internal: true
        has_access_to_all_builds: true
    testers:
      - email: chris@example.com
        first_name: Christopher
        last_name: Thomas
        beta_groups: [Me]
    metadata:
      subtitle: "Passwords and secrets"
  homelab-brain:
    name: Homelab Brain
    bundle_id: com.antimatterstudios.homelabbrain
    app_store_name: Homelab Brain
    versions:
      - version: "2.1.0"
        attach_build:
          strategy: latest_processed
          marketing_version: "2.1.0"
    beta_groups:
      - name: Beta
        is_internal: true
        has_access_to_all_builds: true
    testers:
      - email: homelab@example.com
        beta_groups: [Beta]
`
}

func TestConfigParsingValidationAndSelection(t *testing.T) {
	t.Setenv("TEST_TESTER_EMAIL", "env@example.com")
	path := writeTempConfig(t, `apps:
  first:
    name: First App
    bundle_id: com.example.first
    testers:
      - email: ${TEST_TESTER_EMAIL}
        beta_groups: [Testers]
    beta_groups:
      - name: Testers
`)
	config, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	app := config.Apps["first"]
	if app.AppStoreName != "First App" || app.PrimaryLocale != "en-US" {
		t.Fatalf("defaults not applied: %#v", app)
	}
	if app.Testers[0].Email != "env@example.com" {
		t.Fatalf("env expansion failed: %#v", app.Testers[0])
	}
	if !boolValue(app.BetaGroups[0].IsInternal) || !boolValue(app.BetaGroups[0].HasAccessToAllBuilds) {
		t.Fatalf("group defaults not applied: %#v", app.BetaGroups[0])
	}
	keys, err := SelectApps(config, []string{"com.example.first"})
	if err != nil || len(keys) != 1 || keys[0] != "first" {
		t.Fatalf("select by bundle id: %v %v", keys, err)
	}
	if _, err := SelectApps(config, []string{"missing"}); err == nil {
		t.Fatal("expected unknown app error")
	}

	badCases := []string{
		"apps:\n  x:\n    name: X\n    bundle_id: b\n    unknown_field: true\n",
		"apps:\n  x:\n    name: X\n    bundle_id: b\n    versions:\n      - version: 1.0\n",
		"apps:\n  x:\n    name: X\n    bundle_id: b\n    testers:\n      - email: a@b.c\n        beta_groups: [Missing]\n",
		"apps:\n  x:\n    name: X\n    bundle_id: b\n    versions:\n      - version: \"1.0\"\n        attach_build:\n          strategy: build_number\n",
	}
	for _, bad := range badCases {
		if _, err := LoadConfig(writeTempConfig(t, bad)); err == nil {
			t.Fatalf("expected invalid config to fail: %s", bad)
		}
	}
	t.Setenv("UNSET_FOR_TEST", "")
	badEnv := writeTempConfig(t, "apps:\n  x:\n    name: ${UNSET_FOR_TEST}\n    bundle_id: b\n")
	if _, err := LoadConfig(badEnv); err == nil {
		t.Fatal("expected missing env var error")
	}
}

func TestMultiAppPlanApplyIdempotentAndExport(t *testing.T) {
	path := writeTempConfig(t, multiAppYAML())
	config, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	fake := newFakeClient()
	fake.addApp("app-1", "Trove", "com.antimatterstudios.trove", "trove-password-manager")
	fake.addApp("app-2", "Homelab Brain", "com.antimatterstudios.homelabbrain", "homelab-brain")
	fake.addBuild("build-4", "4", "0.30.0", "VALID", "2026-01-04T00:00:00Z")
	fake.addBuild("build-5", "5", "0.30.0", "PROCESSING", "2026-01-05T00:00:00Z")
	fake.addBuild("build-7", "7", "2.1.0", "VALID", "2026-02-01T00:00:00Z")
	fake.addBuild("build-8", "8", "2.1.0", "VALID", "2026-02-02T00:00:00Z")
	fake.versionLocale = map[string]any{
		"locale": "en-US", "description": "Old description", "keywords": "old",
		"supportUrl": "https://old.example.com", "whatsNew": "",
	}
	fake.appInfoLocale = map[string]any{
		"locale": "en-US", "subtitle": "Old subtitle", "privacyPolicyUrl": "",
	}

	plans := []*Plan{}
	for _, key := range []string{"trove", "homelab-brain"} {
		plan := buildPlan(config, key, fake)
		plans = append(plans, plan)
		if plan.Blocked() {
			t.Fatalf("%s unexpectedly blocked:\n%s", key, formatPlan(plan))
		}
		if plan.Changes() == 0 {
			t.Fatalf("%s expected planned changes", key)
		}
	}
	if fake.count("POST") != 0 || fake.count("PATCH") != 0 {
		t.Fatal("plan must be read-only")
	}
	for _, plan := range plans {
		if err := applyPlan(plan, fake); err != nil {
			t.Fatal(err)
		}
	}
	if fake.count("DELETE") != 0 || fake.count("POST") == 0 || fake.count("PATCH") == 0 {
		t.Fatalf("unexpected calls: %v", fake.calls)
	}
	if fake.attached["version-1"] != "build-4" {
		t.Fatalf("Trove build not pinned to 4: %v", fake.attached)
	}
	attached8 := false
	for _, buildID := range fake.attached {
		if buildID == "build-8" {
			attached8 = true
		}
	}
	if !attached8 {
		t.Fatalf("Homelab Brain should attach latest processed build 8: %v", fake.attached)
	}
	// Second plan must be clean for both apps: idempotency.
	for _, key := range []string{"trove", "homelab-brain"} {
		plan := buildPlan(config, key, fake)
		if plan.Blocked() || plan.Changes() != 0 {
			t.Fatalf("%s not idempotent:\n%s", key, formatPlan(plan))
		}
	}

	// Export snapshots both apps in the same YAML shape. Re-parsing and
	// planning it must also be clean (metadata is manual and current values
	// match what the fake API returns for fields the tool can read).
	fake.calls = nil
	exported, warnings, err := ExportState(config, []string{"homelab-brain", "trove"}, fake)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if len(exported.Apps) != 2 {
		t.Fatalf("expected both apps in export: %#v", exported.Apps)
	}
	if exported.Apps["homelab-brain"].Versions[0].AttachBuild.BuildNumber != "8" {
		t.Fatalf("export should pin attached build: %#v", exported.Apps["homelab-brain"].Versions[0].AttachBuild)
	}
	text, err := dumpConfig(exported)
	if err != nil {
		t.Fatal(err)
	}
	// Export is read-only: no mutating calls.
	if fake.count("POST") != 0 || fake.count("PATCH") != 0 {
		t.Fatal("export must be read-only")
	}
	reloaded, err := LoadConfig(writeTempConfig(t, text))
	if err != nil {
		t.Fatalf("exported YAML does not re-parse: %v\n%s", err, text)
	}
	if len(reloaded.Apps) != 2 {
		t.Fatalf("exported config lost apps:\n%s", text)
	}
	for _, key := range []string{"trove", "homelab-brain"} {
		plan := buildPlan(reloaded, key, fake)
		if plan.Blocked() || plan.Changes() != 0 {
			t.Fatalf("exported config for %s not stable:\n%s", key, formatPlan(plan))
		}
	}
}

func TestManualStepsAndFormatting(t *testing.T) {
	path := writeTempConfig(t, multiAppYAML())
	config, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	fake := newFakeClient()
	fake.addApp("app-1", "Trove", "com.antimatterstudios.trove", "trove-password-manager")
	fake.addVersion("version-1", "app-1", "1.0", "IOS", "PREPARE_FOR_SUBMISSION")
	fake.addBuild("build-4", "4", "0.30.0", "VALID", "2026-01-04T00:00:00Z")
	fake.attached["version-1"] = "build-4"
	fake.versionLocale = map[string]any{
		"locale": "en-US", "description": "Old description", "keywords": "",
		"supportUrl": "", "marketingUrl": "", "promotionalText": "", "whatsNew": "",
	}
	fake.appInfoLocale = map[string]any{
		"locale": "en-US", "subtitle": "Old subtitle", "privacyPolicyUrl": "",
	}
	fake.groups = append(fake.groups, map[string]any{
		"id": "group-1", "type": "betaGroups",
		"attributes": map[string]any{"name": "Me", "isInternalGroup": true, "hasAccessToAllBuilds": true},
	})
	fake.testers = append(fake.testers, map[string]any{
		"id": "tester-1", "type": "betaTesters",
		"attributes": map[string]any{"email": "chris@example.com", "firstName": "Christopher", "lastName": "Thomas", "state": "INSTALLED"},
	})
	fake.groupTesters["group-1"] = []string{"tester-1"}

	plan := buildPlan(config, "trove", fake)
	if plan.Blocked() {
		t.Fatalf("unexpected block:\n%s", formatPlan(plan))
	}
	byResource := map[string]ManualStep{}
	for _, step := range plan.Manual {
		byResource[step.Resource] = step
	}
	assertManual := func(resource, current, desired, whereSubstr string) {
		step, ok := byResource[resource]
		if !ok {
			t.Fatalf("missing manual step %q in %#v", resource, plan.Manual)
		}
		if step.Current != current || step.Desired != desired || !strings.Contains(step.Where, whereSubstr) || step.Link == "" {
			t.Fatalf("bad manual step %q: %#v", resource, step)
		}
		if step.HelpTopic != "metadata" {
			t.Fatalf("bad manual step help topic %q: %#v", step.HelpTopic, step)
		}
	}
	assertManual("version 1.0 > metadata.copyright", "(empty)", "2026 Antimatter Studios", "App Store > Copyright")
	assertManual("version 1.0 > metadata.description", "Old description", "A vault manager", "App Store > en-US > Description")
	assertManual("version 1.0 > metadata.privacy_policy_url", "(empty)", "https://example.com/privacy", "App Information")
	assertManual("version 1.0 > metadata.custom_note", "(empty)", "keep me manual", "metadata.custom_note")
	assertManual("app > metadata.subtitle", "Old subtitle", "Passwords and secrets", "App Information")
	formatted := formatPlan(plan)
	assertManualHelpTopics(t, plan)
	for _, expected := range []string{"Automated:", "Manual:", "Current:", "Desired:", "Where:", "Link:", "Help:", "asc help metadata", "https://appstoreconnect.apple.com/apps/app-1/"} {
		if !strings.Contains(formatted, expected) {
			t.Fatalf("plan output missing %q:\n%s", expected, formatted)
		}
	}
	// Manual-only fields do not block automated apply.
	if plan.Changes() != 0 {
		t.Fatalf("expected no automated changes, got:\n%s", formatted)
	}
}

func TestMissingAppManualCreationAndBlockedApply(t *testing.T) {
	path := writeTempConfig(t, multiAppYAML())
	config, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	fake := newFakeClient()
	plan := buildPlan(config, "trove", fake)
	if !plan.Blocked() || len(plan.Manual) == 0 {
		t.Fatalf("expected blocked plan with manual instructions:\n%s", formatPlan(plan))
	}
	found := false
	for _, step := range plan.Manual {
		if step.Resource == "app trove" {
			found = true
			for _, value := range []string{"Trove", "com.antimatterstudios.trove", "trove-password-manager", "New App"} {
				if !strings.Contains(step.Desired+" "+step.Where, value) {
					t.Fatalf("app creation manual step missing %q: %#v", value, step)
				}
			}
		}
	}
	if !found {
		t.Fatalf("missing app creation manual step: %#v", plan.Manual)
	}
	assertManualHelpTopics(t, plan)
	for _, step := range plan.Manual {
		if step.Resource == "app trove" && step.HelpTopic != "app-creation" {
			t.Fatalf("expected app-creation help topic: %#v", step)
		}
	}
	if err := applyPlan(plan, fake); err == nil {
		t.Fatal("apply must refuse blocked plans")
	}
	if fake.count("POST") != 0 || fake.count("PATCH") != 0 {
		t.Fatalf("blocked apply mutated state: %v", fake.calls)
	}
}

func TestBuildSelectionBlockedStatesAndManualFallback(t *testing.T) {
	path := writeTempConfig(t, `apps:
  x:
    name: X
    bundle_id: com.example.x
    versions:
      - version: "1.0"
        attach_build:
          strategy: build_number
          build_number: "5"
        metadata:
          copyright: "2026"
`)
	config, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	fake := newFakeClient()
	fake.addApp("app-1", "X", "com.example.x", "")
	fake.addVersion("version-1", "app-1", "1.0", "IOS", "READY_FOR_SALE")
	fake.addBuild("build-5", "5", "1.0", "PROCESSING", "2026-01-05T00:00:00Z")
	plan := buildPlan(config, "x", fake)
	if !plan.Blocked() {
		t.Fatalf("processing build should block apply:\n%s", formatPlan(plan))
	}
	if !strings.Contains(formatPlan(plan), "not processed yet") {
		t.Fatalf("expected processing message:\n%s", formatPlan(plan))
	}

	fake.builds[0]["attributes"].(map[string]any)["processingState"] = "VALID"
	fake.attached["version-1"] = "build-5"
	plan = buildPlan(config, "x", fake)
	// Build matches, but READY_FOR_SALE with attached build is fine; then test
	// attach to a non-editable version without a build.
	kf := newFakeClient()
	kf.addApp("app-1", "X", "com.example.x", "")
	kf.addVersion("version-1", "app-1", "1.0", "IOS", "READY_FOR_SALE")
	kf.addBuild("build-5", "5", "1.0", "VALID", "2026-01-05T00:00:00Z")
	nonEditable := buildPlan(config, "x", kf)
	if !nonEditable.Blocked() {
		t.Fatalf("non-editable version attach should block:\n%s", formatPlan(nonEditable))
	}
	found := false
	for _, step := range nonEditable.Manual {
		if step.Resource == "version 1.0 > build" && step.Desired == "1.0 (5)" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected manual build attach instruction: %#v", nonEditable.Manual)
	}
	assertManualHelpTopics(t, nonEditable)
	for _, step := range nonEditable.Manual {
		if step.Resource == "version 1.0 > build" && step.HelpTopic != "build-attachment" {
			t.Fatalf("expected build-attachment help topic: %#v", step)
		}
	}
}

func TestStatusPlanApplyCommandRoutingWithTroveUnavailable(t *testing.T) {
	// Credential checks must fail clearly before touching anything.
	t.Setenv("ASC_KEY_ID", "")
	if code := run([]string{"status"}); code == 0 {
		t.Fatal("status without credentials should fail")
	}
}

func TestExampleConfigParses(t *testing.T) {
	config, err := LoadConfig("examples/app-store-connect.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if len(config.Apps) != 2 {
		t.Fatalf("expected two apps in example, got %d", len(config.Apps))
	}
	keys, err := SelectApps(config, []string{"trove", "homelab-brain"})
	if err != nil || len(keys) != 2 {
		t.Fatalf("select example apps: %v %v", keys, err)
	}
}

func TestEmbeddedHelpTopicsAndCLI(t *testing.T) {
	expected := []string{
		"app-creation", "beta-groups", "build-attachment", "config",
		"metadata", "testers", "troubleshooting", "versions",
	}
	names := HelpTopicNames()
	if len(names) != len(expected) {
		t.Fatalf("unexpected help topics: %v", names)
	}
	for i, name := range expected {
		if names[i] != name {
			t.Fatalf("help topics differ: got %v want %v", names, expected)
		}
		title, body, err := helpTopic(name)
		if err != nil || title == "" || len(body) < 100 || !strings.HasPrefix(body, "# ") {
			t.Fatalf("bad embedded topic %q: title=%q len=%d err=%v", name, title, len(body), err)
		}
		text, ok := HelpTopicText(name)
		if !ok || text != body {
			t.Fatalf("HelpTopicText(%q) failed", name)
		}
	}
	index := HelpIndex()
	for _, name := range expected {
		if !strings.Contains(index, name) {
			t.Fatalf("help index missing topic %q:\n%s", name, index)
		}
	}
	for _, bad := range []string{"missing", "../README", "docs/manual/config", "."} {
		if _, ok := HelpTopicText(bad); ok {
			t.Fatalf("unexpected help topic accepted: %q", bad)
		}
	}
	// `asc help` must work without config or credentials.
	t.Setenv("ASC_KEY_ID", "")
	t.Setenv("ASC_SECRET_FOR_TEST", "never-print-this")
	if code := run([]string{"help", "metadata"}); code != 0 {
		t.Fatalf("asc help metadata exited %d", code)
	}
	if code := run([]string{"help", "no-such-topic"}); code == 0 {
		t.Fatal("unknown help topic should fail")
	}
}

func TestManualReferencesMatchHelpTopics(t *testing.T) {
	// Group mismatch and access mismatch both emit manual beta-group steps.
	path := writeTempConfig(t, `apps:
  x:
    name: X
    bundle_id: com.example.x
    beta_groups:
      - name: Me
        is_internal: false
        has_access_to_all_builds: true
`)
	config, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	fake := newFakeClient()
	fake.addApp("app-1", "X", "com.example.x", "")
	fake.groups = append(fake.groups, map[string]any{
		"id": "group-1", "type": "betaGroups",
		"attributes": map[string]any{"name": "Me", "isInternalGroup": true, "hasAccessToAllBuilds": false},
	})
	plan := buildPlan(config, "x", fake)
	assertManualHelpTopics(t, plan)
	topics := map[string]bool{}
	for _, step := range plan.Manual {
		topics[step.HelpTopic] = true
	}
	for _, want := range []string{"beta-groups"} {
		if !topics[want] {
			t.Fatalf("expected manual help topic %q in %#v", want, plan.Manual)
		}
	}
}

func TestWaitForBuildAndDuplicateTesters(t *testing.T) {
	fake := newFakeClient()
	fake.addApp("app-1", "X", "com.example.x", "")
	fake.addBuild("build-5", "5", "1.0", "PROCESSING", "2026-01-05T00:00:00Z")
	calls := 0
	err := waitForBuild(fake, "app-1", "5", 10*time.Second, func(time.Duration) {
		calls++
		fake.builds[0]["attributes"].(map[string]any)["processingState"] = "VALID"
	})
	if err != nil || calls != 1 {
		t.Fatalf("waitForBuild failed: err=%v calls=%d", err, calls)
	}
	fake.builds[0]["attributes"].(map[string]any)["processingState"] = "FAILED"
	if err := waitForBuild(fake, "app-1", "5", time.Second, func(time.Duration) {}); err == nil || !strings.Contains(err.Error(), "FAILED") {
		t.Fatalf("expected FAILED error, got %v", err)
	}

	path := writeTempConfig(t, `apps:
  x:
    name: X
    bundle_id: com.example.x
    beta_groups:
      - name: Me
    testers:
      - email: dup@example.com
        beta_groups: [Me]
`)
	config, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	fake2 := newFakeClient()
	fake2.addApp("app-1", "X", "com.example.x", "")
	fake2.groups = append(fake2.groups, map[string]any{
		"id": "group-1", "type": "betaGroups",
		"attributes": map[string]any{"name": "Me", "isInternalGroup": true, "hasAccessToAllBuilds": true},
	})
	for _, id := range []string{"tester-a", "tester-b"} {
		fake2.testers = append(fake2.testers, map[string]any{
			"id": id, "type": "betaTesters",
			"attributes": map[string]any{"email": "dup@example.com", "state": "INSTALLED"},
		})
		fake2.groupTesters["group-1"] = append(fake2.groupTesters["group-1"], id)
	}
	plan := buildPlan(config, "x", fake2)
	if plan.Blocked() || plan.Changes() != 0 {
		t.Fatalf("duplicate testers should not block: %s", formatPlan(plan))
	}
	if !strings.Contains(formatPlan(plan), "duplicate") {
		t.Fatalf("expected duplicate note: %s", formatPlan(plan))
	}
}
