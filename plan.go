package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"net/url"
)

var attachableStates = map[string]bool{
	"PREPARE_FOR_SUBMISSION": true,
	"DEVELOPER_REJECTED":     true,
	"REJECTED":               true,
	"METADATA_REJECTED":      true,
	"INVALID_BINARY":         true,
}

type Build struct {
	ID               string
	Number           string
	MarketingVersion string
	ProcessingState  string
	UploadedDate     string
	Expired          bool
}

type Action struct {
	Kind        string
	Description string
	Run         func(Client, *PlanContext) error
}

type Entry struct {
	Status string // ok, plan, error
	Text   string
	Action *Action
}

type ManualStep struct {
	Resource  string
	Current   string
	Desired   string
	Where     string
	Link      string
	HelpTopic string
}

type PlanContext struct {
	AppID     string
	BundleIDs map[string]string
	Versions  map[string]string
	Groups    map[string]string
	Testers   map[string]string
}

type Plan struct {
	AppKey   string
	AppName  string
	BundleID string
	Entries  []Entry
	Manual   []ManualStep
	Context  *PlanContext
	mask     []string
}

func (p *Plan) Changes() int {
	count := 0
	for _, entry := range p.Entries {
		if entry.Action != nil {
			count++
		}
	}
	return count
}

func (p *Plan) Blocked() bool {
	for _, entry := range p.Entries {
		if entry.Status == "error" {
			return true
		}
	}
	return false
}

func (p *Plan) AddManual(resource, current, desired, where, link, topic string) {
	if current == "" {
		current = "(empty)"
	}
	p.Manual = append(p.Manual, ManualStep{
		Resource: resource, Current: current, Desired: desired, Where: where, Link: link,
		HelpTopic: topic,
	})
}

func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}

func asList(v any) []any {
	if l, ok := v.([]any); ok {
		return l
	}
	return nil
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func asBool(v any) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return false
}

func items(resp map[string]any) []map[string]any {
	var result []map[string]any
	for _, raw := range asList(resp["data"]) {
		if item, ok := raw.(map[string]any); ok {
			result = append(result, item)
		}
	}
	return result
}

func attrs(item map[string]any) map[string]any {
	return asMap(item["attributes"])
}

func dataObject(resp map[string]any) (map[string]any, bool) {
	item, ok := resp["data"].(map[string]any)
	return item, ok && item != nil
}

func idOf(item map[string]any) string {
	return asString(item["id"])
}

func query(path string, params url.Values) string {
	return path + "?" + params.Encode()
}

func listApps(c Client, bundleID string) ([]map[string]any, error) {
	params := url.Values{}
	params.Set("filter[bundleId]", bundleID)
	params.Set("fields[apps]", "name,bundleId,sku,primaryLocale")
	params.Set("limit", "10")
	resp, err := c.Do("GET", query("v1/apps", params), nil)
	if err != nil {
		return nil, err
	}
	return items(resp), nil
}

func listVersions(c Client, appID, version, platform string) ([]map[string]any, error) {
	params := url.Values{}
	params.Set("filter[platform]", platform)
	params.Set("filter[versionString]", version)
	params.Set("fields[appStoreVersions]", "versionString,platform,appStoreState,appVersionState,releaseType,copyright,earliestReleaseDate")
	params.Set("limit", "10")
	// App-scoped collection: /v1/appStoreVersions collection listing is
	// forbidden for App Manager keys, but the app's own collection works.
	resp, err := c.Do("GET", query(fmt.Sprintf("v1/apps/%s/appStoreVersions", appID), params), nil)
	if err != nil {
		return nil, err
	}
	return items(resp), nil
}

func includedPrereleaseVersions(resp map[string]any) map[string]string {
	result := map[string]string{}
	for _, raw := range asList(resp["included"]) {
		item, ok := raw.(map[string]any)
		if !ok || asString(item["type"]) != "preReleaseVersions" {
			continue
		}
		result[idOf(item)] = asString(attrs(item)["version"])
	}
	return result
}

func parseBuild(item map[string]any, included map[string]string) Build {
	a := attrs(item)
	marketing := ""
	if rel := asMap(asMap(item["relationships"])["preReleaseVersion"]); rel != nil {
		if data := asMap(rel["data"]); data != nil {
			marketing = included[idOf(data)]
		}
	}
	return Build{
		ID:               idOf(item),
		Number:           asString(a["version"]),
		MarketingVersion: marketing,
		ProcessingState:  asString(a["processingState"]),
		UploadedDate:     asString(a["uploadedDate"]),
		Expired:          asBool(a["expired"]),
	}
}

func listBuilds(c Client, appID, marketingVersion string) ([]Build, error) {
	params := url.Values{}
	params.Set("filter[app]", appID)
	params.Set("sort", "-uploadedDate")
	params.Set("limit", "200")
	params.Set("fields[builds]", "version,processingState,uploadedDate,expired")
	params.Set("include", "preReleaseVersion")
	params.Set("fields[preReleaseVersions]", "version,platform")
	if marketingVersion != "" {
		params.Set("filter[preReleaseVersion.version]", marketingVersion)
	}
	resp, err := c.Do("GET", query("v1/builds", params), nil)
	if err != nil {
		return nil, err
	}
	included := includedPrereleaseVersions(resp)
	var builds []Build
	for _, item := range items(resp) {
		builds = append(builds, parseBuild(item, included))
	}
	return builds, nil
}

func getAttachedBuild(c Client, versionID string) (*Build, error) {
	params := url.Values{}
	params.Set("fields[builds]", "version,processingState,uploadedDate,expired")
	resp, err := c.Do("GET", query(fmt.Sprintf("v1/appStoreVersions/%s/build", versionID), params), nil)
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	raw, ok := resp["data"].(map[string]any)
	if !ok || raw == nil {
		return nil, nil
	}
	build := parseBuild(raw, includedPrereleaseVersions(resp))
	return &build, nil
}

func listBetaGroups(c Client, appID string) ([]map[string]any, error) {
	params := url.Values{}
	params.Set("filter[app]", appID)
	params.Set("fields[betaGroups]", "name,isInternalGroup,hasAccessToAllBuilds")
	params.Set("limit", "200")
	resp, err := c.Do("GET", query("v1/betaGroups", params), nil)
	if err != nil {
		return nil, err
	}
	return items(resp), nil
}

func listGroupTesters(c Client, groupID string) ([]map[string]any, error) {
	params := url.Values{}
	params.Set("fields[betaTesters]", "email,firstName,lastName,inviteType,state")
	params.Set("limit", "200")
	resp, err := c.Do("GET", query(fmt.Sprintf("v1/betaGroups/%s/betaTesters", groupID), params), nil)
	if err != nil {
		return nil, err
	}
	return items(resp), nil
}

func findTestersByEmail(c Client, appID, email string) ([]map[string]any, error) {
	params := url.Values{}
	params.Set("filter[apps]", appID)
	params.Set("filter[email]", email)
	params.Set("fields[betaTesters]", "email,firstName,lastName,inviteType,state")
	params.Set("limit", "10")
	resp, err := c.Do("GET", query("v1/betaTesters", params), nil)
	if err != nil {
		return nil, err
	}
	var result []map[string]any
	for _, item := range items(resp) {
		if strings.EqualFold(asString(attrs(item)["email"]), email) {
			result = append(result, item)
		}
	}
	return result, nil
}

func buildLabel(b Build) string {
	if b.MarketingVersion != "" {
		return fmt.Sprintf("%s (%s)", b.MarketingVersion, b.Number)
	}
	return "build " + b.Number
}

func selectBuild(attach *AttachBuildConfig, builds []Build) (*Build, string) {
	marketing := string(attach.MarketingVersion)
	if marketing != "" {
		var filtered []Build
		for _, b := range builds {
			if b.MarketingVersion == "" || b.MarketingVersion == marketing {
				filtered = append(filtered, b)
			}
		}
		builds = filtered
	}
	if attach.Strategy == "build_number" {
		wanted := string(attach.BuildNumber)
		var matching []Build
		for _, b := range builds {
			if b.Number == wanted {
				matching = append(matching, b)
			}
		}
		if len(matching) == 0 {
			msg := fmt.Sprintf("build %s was not found", wanted)
			if marketing != "" {
				msg += " for version " + marketing
			}
			return nil, msg
		}
		for _, b := range matching {
			if b.ProcessingState == "VALID" {
				return &b, ""
			}
		}
		return nil, fmt.Sprintf("build %s is not processed yet (state: %s)", wanted, matching[0].ProcessingState)
	}
	var valid []Build
	for _, b := range builds {
		if b.ProcessingState == "VALID" {
			valid = append(valid, b)
		}
	}
	if len(valid) == 0 {
		msg := "no processed build is available"
		if marketing != "" {
			msg += " for version " + marketing
		}
		return nil, msg
	}
	sort.SliceStable(valid, func(i, j int) bool {
		ni, _ := strconv.Atoi(valid[i].Number)
		nj, _ := strconv.Atoi(valid[j].Number)
		if ni != nj {
			return ni > nj
		}
		return valid[i].UploadedDate > valid[j].UploadedDate
	})
	return &valid[0], ""
}

type MetadataCurrent struct {
	Copyright       string
	VersionAttrs    map[string]string
	AppInfoAttrs    map[string]string
	Available       bool
	VersionLocaleID string
	AppInfoID       string
	AppInfoLocaleID string
}

func readMetadata(c Client, appID, versionID, locale string, versionAttrs map[string]any) MetadataCurrent {
	current := MetadataCurrent{
		VersionAttrs: map[string]string{},
		AppInfoAttrs: map[string]string{},
	}
	if versionID != "" {
		current.Available = true
		current.Copyright = asString(versionAttrs["copyright"])
		params := url.Values{}
		params.Set("filter[locale]", locale)
		params.Set("fields[appStoreVersionLocalizations]", "locale,description,keywords,marketingUrl,promotionalText,supportUrl,whatsNew")
		params.Set("limit", "10")
		if resp, err := c.Do("GET", query(fmt.Sprintf("v1/appStoreVersions/%s/appStoreVersionLocalizations", versionID), params), nil); err == nil {
			if locs := items(resp); len(locs) > 0 {
				current.VersionLocaleID = idOf(locs[0])
				a := attrs(locs[0])
				current.VersionAttrs["description"] = asString(a["description"])
				current.VersionAttrs["keywords"] = asString(a["keywords"])
				current.VersionAttrs["marketing_url"] = asString(a["marketingUrl"])
				current.VersionAttrs["promotional_text"] = asString(a["promotionalText"])
				current.VersionAttrs["support_url"] = asString(a["supportUrl"])
				current.VersionAttrs["whats_new"] = asString(a["whatsNew"])
			}
		}
	}
	// App Info localizations hold subtitle and privacy policy URL. Missing or
	// unsupported reads simply leave those current values empty (manual steps
	// still show the desired value).
	params := url.Values{}
	params.Set("fields[appInfos]", "appStoreState")
	params.Set("limit", "10")
	if resp, err := c.Do("GET", query(fmt.Sprintf("v1/apps/%s/appInfos", appID), params), nil); err == nil {
		infos := items(resp)
		if len(infos) > 0 {
			chosen := infos[0]
			for _, info := range infos {
				if asString(attrs(info)["appStoreState"]) == "PREPARE_FOR_SUBMISSION" {
					chosen = info
					break
				}
			}
			current.AppInfoID = idOf(chosen)
			lparams := url.Values{}
			lparams.Set("filter[locale]", locale)
			lparams.Set("fields[appInfoLocalizations]", "locale,name,subtitle,privacyPolicyUrl,privacyChoicesUrl,privacyPolicyText")
			lparams.Set("limit", "10")
			if lresp, err := c.Do("GET", query(fmt.Sprintf("v1/appInfos/%s/appInfoLocalizations", current.AppInfoID), lparams), nil); err == nil {
				if locs := items(lresp); len(locs) > 0 {
					current.AppInfoLocaleID = idOf(locs[0])
					a := attrs(locs[0])
					current.AppInfoAttrs["name"] = asString(a["name"])
					current.AppInfoAttrs["subtitle"] = asString(a["subtitle"])
					current.AppInfoAttrs["privacy_policy_url"] = asString(a["privacyPolicyUrl"])
					current.AppInfoAttrs["privacy_choices_url"] = asString(a["privacyChoicesUrl"])
					current.AppInfoAttrs["privacy_policy_text"] = asString(a["privacyPolicyText"])
				}
			}
		}
	}
	return current
}

var versionMetadataKeys = map[string]string{
	"description":      "description",
	"keywords":         "keywords",
	"marketing_url":    "marketing_url",
	"promotional_text": "promotional_text",
	"support_url":      "support_url",
	"whats_new":        "whats_new",
}

var appMetadataKeys = map[string]string{
	"subtitle":            "subtitle",
	"privacy_policy_url":  "privacy_policy_url",
	"privacy_choices_url": "privacy_choices_url",
	"privacy_policy_text": "privacy_policy_text",
}

var versionFieldLabels = map[string]string{
	"description":      "Description",
	"keywords":         "Keywords",
	"marketing_url":    "Marketing URL",
	"promotional_text": "Promotional Text",
	"support_url":      "Support URL",
	"whats_new":        "What's New",
}

func metadataManualSteps(plan *Plan, app AppConfig, appID, versionID, version, locale, title string,
	metadata map[string]ScalarString, current MetadataCurrent) {
	link := "https://appstoreconnect.apple.com/apps"
	if appID != "" {
		link = fmt.Sprintf("https://appstoreconnect.apple.com/apps/%s/distribution/ios/version/%s", appID, version)
	}
	appInfoLink := "https://appstoreconnect.apple.com/apps"
	if appID != "" {
		appInfoLink = fmt.Sprintf("https://appstoreconnect.apple.com/apps/%s/appinfo", appID)
	}
	for _, key := range sortedKeys(metadata) {
		desired := string(metadata[key])
		currentValue := ""
		location := ""
		currentLink := link
		if key == "copyright" {
			currentValue = current.Copyright
			location = fmt.Sprintf("App Store Connect > %s > %s > App Store > Copyright", app.AppStoreName, title)
		} else if _, ok := versionMetadataKeys[key]; ok {
			currentValue = current.VersionAttrs[key]
			label := versionFieldLabels[key]
			if label == "" {
				label = key
			}
			location = fmt.Sprintf("App Store Connect > %s > %s > App Store > %s > %s", app.AppStoreName, title, locale, label)
		} else if _, ok := appMetadataKeys[key]; ok {
			currentValue = current.AppInfoAttrs[key]
			label := key
			if key == "subtitle" {
				label = "Subtitle"
			} else if key == "privacy_policy_url" {
				label = "Privacy Policy URL"
			}
			location = fmt.Sprintf("App Store Connect > %s > App Information > %s > %s", app.AppStoreName, locale, label)
			currentLink = appInfoLink
		} else {
			location = fmt.Sprintf("App Store Connect > %s > %s > metadata.%s (set manually; no API mapping)", app.AppStoreName, title, key)
		}
		resource := fmt.Sprintf("version %s > metadata.%s", title, key)
		plan.AddManual(resource, currentValue, desired, location, currentLink, "metadata")
	}
}

func versionAttributes(v VersionConfig) map[string]any {
	attrs := map[string]any{
		"platform":      v.Platform,
		"versionString": string(v.Version),
		"releaseType":   v.ReleaseType,
	}
	if raw, ok := v.Metadata["copyright"]; ok && raw != "" {
		attrs["copyright"] = string(raw)
	}
	if v.EarliestReleaseDate != "" {
		attrs["earliestReleaseDate"] = v.EarliestReleaseDate
	}
	return attrs
}

func buildPlan(config *Config, key string, c Client) *Plan {
	planClient = c
	app := config.Apps[key]
	plan := &Plan{
		AppKey: key, AppName: app.Name, BundleID: app.BundleID,
		Context: &PlanContext{BundleIDs: map[string]string{}, Versions: map[string]string{}, Groups: map[string]string{}, Testers: map[string]string{}},
		mask:    append([]string(nil), config.mask...),
	}
	ctx := plan.Context
	apps, err := listApps(c, app.BundleID)
	if err != nil {
		plan.Entries = append(plan.Entries, Entry{Status: "error", Text: err.Error()})
		return plan
	}
	if len(apps) > 1 {
		plan.Entries = append(plan.Entries, Entry{Status: "error", Text: fmt.Sprintf("more than one app has bundle id %q", app.BundleID)})
		return plan
	}
	if len(apps) == 0 {
		plan.Entries = append(plan.Entries, Entry{Status: "error", Text: fmt.Sprintf("app %s is missing from App Store Connect", app.BundleID)})
		sku := app.SKU
		if sku == "" {
			sku = "(choose a unique SKU)"
		}
		plan.AddManual(
			"app "+key,
			"not found",
			fmt.Sprintf("create app: Platform=iOS, Name=%q, Primary Language=%s, Bundle ID=%s, SKU=%s, User Access=Full Access",
				app.AppStoreName, app.PrimaryLocale, app.BundleID, sku),
			"App Store Connect > Apps > + > New App",
			"https://appstoreconnect.apple.com/apps",
			"app-creation",
		)
		return plan
	}
	application := apps[0]
	appID := idOf(application)
	ctx.AppID = appID
	actualName := asString(attrs(application)["name"])
	if actualName != app.AppStoreName {
		plan.Entries = append(plan.Entries, Entry{
			Status: "error",
			Text:   fmt.Sprintf("app name is %q, config expects %q (not changed automatically)", actualName, app.AppStoreName),
		})
		plan.AddManual(
			"app > app_store_name", actualName, app.AppStoreName,
			fmt.Sprintf("App Store Connect > %s > App Information > Name", app.AppStoreName),
			fmt.Sprintf("https://appstoreconnect.apple.com/apps/%s/appinfo", appID),
			"app-creation",
		)
	} else {
		plan.Entries = append(plan.Entries, Entry{Status: "ok", Text: fmt.Sprintf("app %s (%s) exists", app.AppStoreName, app.BundleID)})
	}

	// Bundle IDs, capabilities and provisioning profiles for the app and its extensions.
	planSigning(plan, app, c)

	// App-level metadata, categories, age rating and export compliance.
	var appInfoCurrent MetadataCurrent
	if len(app.Metadata) > 0 || app.Categories != nil || len(app.AgeRating) > 0 {
		appInfoCurrent = readAppInfoMetadata(c, appID, app.PrimaryLocale)
	}
	if len(app.Metadata) > 0 {
		planAppMetadata(plan, app, appID, appInfoCurrent)
	}
	planCategories(plan, app, appInfoCurrent)
	planAgeRating(plan, app, appInfoCurrent)
	planExportCompliance(plan, app, appID)

	for _, desired := range app.Versions {
		versionString := string(desired.Version)
		platform := desired.Platform
		vkey := platform + "/" + versionString
		title := fmt.Sprintf("version %s (%s)", versionString, platform)
		found, err := listVersions(c, appID, versionString, platform)
		if err != nil {
			plan.Entries = append(plan.Entries, Entry{Status: "error", Text: err.Error()})
			continue
		}
		if len(found) > 1 {
			plan.Entries = append(plan.Entries, Entry{Status: "error", Text: fmt.Sprintf("more than one App Store version %s exists", title)})
			continue
		}
		versionID := ""
		state := ""
		var versionAttrs map[string]any
		if len(found) > 0 {
			item := found[0]
			versionID = idOf(item)
			ctx.Versions[vkey] = versionID
			versionAttrs = attrs(item)
			state = asString(versionAttrs["appStoreState"])
			if state == "" {
				state = asString(versionAttrs["appVersionState"])
			}
			if state == "" {
				state = "UNKNOWN"
			}
			plan.Entries = append(plan.Entries, Entry{Status: "ok", Text: fmt.Sprintf("%s exists (state: %s)", title, state)})
		} else {
			desiredCopy := desired
			create := &Action{
				Kind:        "create_version",
				Description: "create " + title,
				Run: func(c Client, context *PlanContext) error {
					body := map[string]any{"data": map[string]any{
						"type":       "appStoreVersions",
						"attributes": versionAttributes(desiredCopy),
						"relationships": map[string]any{
							"app": map[string]any{"data": map[string]any{"type": "apps", "id": context.AppID}},
						},
					}}
					resp, err := c.Do("POST", "v1/appStoreVersions", body)
					if err != nil {
						return err
					}
					created, ok := dataObject(resp)
					if !ok {
						return fmt.Errorf("creating %s returned no id", title)
					}
					context.Versions[vkey] = idOf(created)
					return nil
				},
			}
			plan.Entries = append(plan.Entries, Entry{Status: "plan", Text: "create " + title, Action: create})
		}

		if desired.AttachBuild != nil {
			builds, err := listBuilds(c, appID, string(desired.AttachBuild.MarketingVersion))
			if err != nil {
				plan.Entries = append(plan.Entries, Entry{Status: "error", Text: err.Error()})
			} else if desiredBuild, message := selectBuild(desired.AttachBuild, builds); message != "" {
				plan.Entries = append(plan.Entries, Entry{Status: "error", Text: fmt.Sprintf("%s: %s", title, message)})
			} else {
				var current *Build
				var currentErr error
				if versionID != "" {
					current, currentErr = getAttachedBuild(c, versionID)
				}
				if currentErr != nil {
					plan.Entries = append(plan.Entries, Entry{Status: "error", Text: currentErr.Error()})
				} else if current != nil && current.ID == desiredBuild.ID {
					plan.Entries = append(plan.Entries, Entry{Status: "ok", Text: fmt.Sprintf("%s is attached to build %s", title, buildLabel(*desiredBuild))})
				} else if versionID != "" && !attachableStates[state] {
					plan.Entries = append(plan.Entries, Entry{
						Status: "error",
						Text:   fmt.Sprintf("%s is %s and cannot attach a build until it is editable", title, state),
					})
					currentLabel := "(none)"
					if current != nil {
						currentLabel = buildLabel(*current)
					}
					link := fmt.Sprintf("https://appstoreconnect.apple.com/apps/%s/distribution/ios/version/%s", appID, versionString)
					plan.AddManual("version "+versionString+" > build", currentLabel, buildLabel(*desiredBuild),
						fmt.Sprintf("App Store Connect > %s > Distribution > %s > Build", app.AppStoreName, versionString), link, "build-attachment")
				} else {
					description := fmt.Sprintf("attach build %s to %s", buildLabel(*desiredBuild), title)
					if current != nil {
						description = fmt.Sprintf("replace attached build %s with %s on %s", buildLabel(*current), buildLabel(*desiredBuild), title)
					}
					buildID := desiredBuild.ID
					vkeyCopy := vkey
					action := &Action{
						Kind:        "attach_build",
						Description: description,
						Run: func(c Client, context *PlanContext) error {
							vid := context.Versions[vkeyCopy]
							if vid == "" {
								return fmt.Errorf("no version id for %s after create", versionString)
							}
							_, err := c.Do("PATCH", fmt.Sprintf("v1/appStoreVersions/%s/relationships/build", vid), map[string]any{
								"data": map[string]any{"type": "builds", "id": buildID},
							})
							return err
						},
					}
					plan.Entries = append(plan.Entries, Entry{Status: "plan", Text: description, Action: action})
				}
			}
		}

		if versionID != "" {
			updates := map[string]any{}
			if currentRelease := asString(versionAttrs["releaseType"]); currentRelease != "" && currentRelease != desired.ReleaseType {
				updates["releaseType"] = desired.ReleaseType
			}
			if desired.EarliestReleaseDate != "" && asString(versionAttrs["earliestReleaseDate"]) != desired.EarliestReleaseDate {
				updates["earliestReleaseDate"] = desired.EarliestReleaseDate
			}
			if len(updates) > 0 {
				vid := versionID
				attrsCopy := cloneAnyMap(updates)
				desc := fmt.Sprintf("update %s (%s)", title, changeSummary(updates))
				action := &Action{Kind: "update_version", Description: desc, Run: func(c Client, context *PlanContext) error {
					_, err := c.Do("PATCH", fmt.Sprintf("v1/appStoreVersions/%s", vid), map[string]any{
						"data": map[string]any{"type": "appStoreVersions", "id": vid, "attributes": attrsCopy},
					})
					return err
				}}
				plan.Entries = append(plan.Entries, Entry{Status: "plan", Text: desc, Action: action})
			}
		}
		current := readMetadata(c, appID, versionID, desired.Locale, versionAttrs)
		if len(desired.Metadata) > 0 {
			planVersionMetadata(plan, app, appID, versionID, vkey, versionString, desired.Locale, title, desired.Metadata, current, config.BaseDir)
		}
		if len(desired.Screenshots) > 0 {
			planScreenshots(plan, app, versionID, vkey, title, desired.Locale, config.BaseDir, desired.Screenshots, current)
		}
		if desired.ReviewDetails != nil {
			planReviewDetails(plan, app, versionID, vkey, title, desired.ReviewDetails)
		}
	}

	// Beta groups.
	for _, desired := range app.BetaGroups {
		name := desired.Name
		allGroups, err := listBetaGroups(c, appID)
		if err != nil {
			plan.Entries = append(plan.Entries, Entry{Status: "error", Text: err.Error()})
			continue
		}
		var matches []map[string]any
		for _, group := range allGroups {
			if asString(attrs(group)["name"]) == name {
				matches = append(matches, group)
			}
		}
		if len(matches) > 1 {
			plan.Entries = append(plan.Entries, Entry{Status: "error", Text: fmt.Sprintf("more than one beta group is named %q", name)})
			continue
		}
		if len(matches) == 0 {
			desiredCopy := desired
			label := "internal"
			if !boolValue(desiredCopy.IsInternal) {
				label = "external"
			}
			create := &Action{
				Kind:        "create_beta_group",
				Description: fmt.Sprintf("create beta group %s (%s)", name, label),
				Run: func(c Client, context *PlanContext) error {
					resp, err := c.Do("POST", "v1/betaGroups", map[string]any{"data": map[string]any{
						"type": "betaGroups",
						"attributes": map[string]any{
							"name":            desiredCopy.Name,
							"isInternalGroup": boolValue(desiredCopy.IsInternal),
						},
						"relationships": map[string]any{
							"app": map[string]any{"data": map[string]any{"type": "apps", "id": context.AppID}},
						},
					}})
					if err != nil {
						return err
					}
					group, ok := dataObject(resp)
					if !ok {
						return fmt.Errorf("creating beta group %s returned no id", desiredCopy.Name)
					}
					context.Groups[desiredCopy.Name] = idOf(group)
					if boolValue(desiredCopy.HasAccessToAllBuilds) && !asBool(attrs(group)["hasAccessToAllBuilds"]) {
						_, err := c.Do("PATCH", fmt.Sprintf("v1/betaGroups/%s", idOf(group)), map[string]any{
							"data": map[string]any{
								"type": "betaGroups", "id": idOf(group),
								"attributes": map[string]any{"hasAccessToAllBuilds": true},
							},
						})
						return err
					}
					return nil
				},
			}
			plan.Entries = append(plan.Entries, Entry{Status: "plan", Text: create.Description, Action: create})
			continue
		}
		group := matches[0]
		groupID := idOf(group)
		ctx.Groups[name] = groupID
		a := attrs(group)
		actualInternal := asBool(a["isInternalGroup"])
		actualAll := asBool(a["hasAccessToAllBuilds"])
		label := "internal"
		if !actualInternal {
			label = "external"
		}
		plan.Entries = append(plan.Entries, Entry{Status: "ok", Text: fmt.Sprintf("beta group %s exists (%s)", name, label)})
		groupLink := fmt.Sprintf("https://appstoreconnect.apple.com/apps/%s/testflight/groups/%s", appID, groupID)
		if actualInternal != boolValue(desired.IsInternal) {
			desiredType := "internal"
			if !boolValue(desired.IsInternal) {
				desiredType = "external"
			}
			plan.Entries = append(plan.Entries, Entry{
				Status: "error",
				Text:   fmt.Sprintf("beta group %s is %s, config expects %s (cannot change group type via API)", name, label, desiredType),
			})
			plan.AddManual("beta group "+name+" > type", label, desiredType,
				fmt.Sprintf("App Store Connect > %s > TestFlight > %s Groups > %s > Group Type", app.AppStoreName, strings.Title(label), name), groupLink, "beta-groups")
		}
		if actualAll != boolValue(desired.HasAccessToAllBuilds) {
			wanted := boolValue(desired.HasAccessToAllBuilds)
			desc := fmt.Sprintf("set beta group %s has_access_to_all_builds to %v", name, wanted)
			action := &Action{
				Kind:        "update_beta_group",
				Description: desc,
				Run: func(c Client, context *PlanContext) error {
					_, err := c.Do("PATCH", fmt.Sprintf("v1/betaGroups/%s", groupID), map[string]any{
						"data": map[string]any{
							"type": "betaGroups", "id": groupID,
							"attributes": map[string]any{"hasAccessToAllBuilds": wanted},
						},
					})
					return err
				},
			}
			plan.Entries = append(plan.Entries, Entry{Status: "plan", Text: desc, Action: action})
			plan.AddManual("beta group "+name+" > has_access_to_all_builds",
				fmt.Sprintf("%v", actualAll), fmt.Sprintf("%v", wanted),
				fmt.Sprintf("App Store Connect > %s > TestFlight > Groups > %s > Access to Builds (if API update is rejected)", app.AppStoreName, name), groupLink, "beta-groups")
		}
	}

	memberships := map[string]map[string]bool{}
	for _, desired := range app.BetaGroups {
		if groupID := ctx.Groups[desired.Name]; groupID != "" {
			set := map[string]bool{}
			list, err := listGroupTesters(c, groupID)
			if err != nil {
				plan.Entries = append(plan.Entries, Entry{Status: "error", Text: err.Error()})
				continue
			}
			for _, tester := range list {
				set[strings.ToLower(asString(attrs(tester)["email"]))] = true
			}
			memberships[desired.Name] = set
		}
	}

	for _, desired := range app.Testers {
		matches, err := findTestersByEmail(c, appID, desired.Email)
		if err != nil {
			plan.Entries = append(plan.Entries, Entry{Status: "error", Text: err.Error()})
			continue
		}
		if len(matches) > 1 {
			sort.SliceStable(matches, func(i, j int) bool { return idOf(matches[i]) < idOf(matches[j]) })
			plan.Entries = append(plan.Entries, Entry{
				Status: "ok",
				Text: fmt.Sprintf("tester %s has %d duplicate App Store Connect records; using %s (duplicates are not deleted)",
					desired.Email, len(matches), idOf(matches[0])),
			})
		}
		if len(matches) == 0 {
			groups := append([]string(nil), desired.BetaGroups...)
			desiredCopy := desired
			desc := fmt.Sprintf("create tester %s", desired.Email)
			if len(groups) > 0 {
				desc += " in beta group(s) " + strings.Join(groups, ", ")
			}
			action := &Action{
				Kind:        "create_tester",
				Description: desc,
				Run: func(c Client, context *PlanContext) error {
					attributes := map[string]any{"email": desiredCopy.Email}
					if desiredCopy.FirstName != "" {
						attributes["firstName"] = desiredCopy.FirstName
					}
					if desiredCopy.LastName != "" {
						attributes["lastName"] = desiredCopy.LastName
					}
					data := map[string]any{"type": "betaTesters", "attributes": attributes}
					var groupData []any
					for _, name := range groups {
						if gid := context.Groups[name]; gid != "" {
							groupData = append(groupData, map[string]any{"type": "betaGroups", "id": gid})
						}
					}
					if len(groupData) > 0 {
						data["relationships"] = map[string]any{"betaGroups": map[string]any{"data": groupData}}
					}
					resp, err := c.Do("POST", "v1/betaTesters", map[string]any{"data": data})
					if err != nil {
						return err
					}
					created, ok := dataObject(resp)
					if !ok {
						return fmt.Errorf("creating tester %s returned no id", desiredCopy.Email)
					}
					context.Testers[strings.ToLower(desiredCopy.Email)] = idOf(created)
					return nil
				},
			}
			plan.Entries = append(plan.Entries, Entry{Status: "plan", Text: desc, Action: action})
			continue
		}
		tester := matches[0]
		testerID := idOf(tester)
		ctx.Testers[strings.ToLower(desired.Email)] = testerID
		a := attrs(tester)
		plan.Entries = append(plan.Entries, Entry{
			Status: "ok",
			Text:   fmt.Sprintf("tester %s exists (state: %s)", desired.Email, asString(a["state"])),
		})
		updates := map[string]string{}
		if desired.FirstName != "" && asString(a["firstName"]) != desired.FirstName {
			updates["firstName"] = desired.FirstName
		}
		if desired.LastName != "" && asString(a["lastName"]) != desired.LastName {
			updates["lastName"] = desired.LastName
		}
		if len(updates) > 0 {
			updatesCopy := map[string]any{}
			var parts []string
			for _, key := range sortedKeys(updates) {
				updatesCopy[key] = updates[key]
				parts = append(parts, fmt.Sprintf("%s=%q", key, updates[key]))
			}
			desc := fmt.Sprintf("update tester %s (%s)", desired.Email, strings.Join(parts, ", "))
			action := &Action{
				Kind:        "update_tester",
				Description: desc,
				Run: func(c Client, context *PlanContext) error {
					_, err := c.Do("PATCH", fmt.Sprintf("v1/betaTesters/%s", testerID), map[string]any{
						"data": map[string]any{"type": "betaTesters", "id": testerID, "attributes": updatesCopy},
					})
					return err
				},
			}
			plan.Entries = append(plan.Entries, Entry{Status: "plan", Text: desc, Action: action})
		}
		for _, groupName := range desired.BetaGroups {
			groupID := ctx.Groups[groupName]
			if groupID == "" {
				// Group creation is planned in the same run; create_tester adds
				// the membership once the group id exists. Existing testers need
				// an explicit add action that resolves the group at apply time.
				desc := fmt.Sprintf("add tester %s to beta group %s", desired.Email, groupName)
				action := &Action{
					Kind:        "add_tester_to_group",
					Description: desc,
					Run: func(c Client, context *PlanContext) error {
						gid := context.Groups[groupName]
						if gid == "" {
							return fmt.Errorf("no beta group id for %s", groupName)
						}
						_, err := c.Do("POST", fmt.Sprintf("v1/betaGroups/%s/relationships/betaTesters", gid), map[string]any{
							"data": []any{map[string]any{"type": "betaTesters", "id": testerID}},
						})
						return err
					},
				}
				plan.Entries = append(plan.Entries, Entry{Status: "plan", Text: desc, Action: action})
				continue
			}
			if memberships[groupName][strings.ToLower(desired.Email)] {
				plan.Entries = append(plan.Entries, Entry{
					Status: "ok",
					Text:   fmt.Sprintf("tester %s is in beta group %s", desired.Email, groupName),
				})
				continue
			}
			desc := fmt.Sprintf("add tester %s to beta group %s", desired.Email, groupName)
			action := &Action{
				Kind:        "add_tester_to_group",
				Description: desc,
				Run: func(c Client, context *PlanContext) error {
					_, err := c.Do("POST", fmt.Sprintf("v1/betaGroups/%s/relationships/betaTesters", groupID), map[string]any{
						"data": []any{map[string]any{"type": "betaTesters", "id": testerID}},
					})
					return err
				},
			}
			plan.Entries = append(plan.Entries, Entry{Status: "plan", Text: desc, Action: action})
		}
	}

	return plan
}

// readAppInfoMetadata reads only app info localizations (used for app-level
// metadata). It never errors: unavailable reads leave current values blank.
func readAppInfoMetadata(c Client, appID, locale string) MetadataCurrent {
	current := MetadataCurrent{VersionAttrs: map[string]string{}, AppInfoAttrs: map[string]string{}}
	params := url.Values{}
	params.Set("fields[appInfos]", "appStoreState")
	params.Set("limit", "10")
	resp, err := c.Do("GET", query(fmt.Sprintf("v1/apps/%s/appInfos", appID), params), nil)
	if err != nil {
		return current
	}
	infos := items(resp)
	if len(infos) == 0 {
		return current
	}
	chosen := infos[0]
	for _, info := range infos {
		if asString(attrs(info)["appStoreState"]) == "PREPARE_FOR_SUBMISSION" {
			chosen = info
			break
		}
	}
	current.AppInfoID = idOf(chosen)
	lparams := url.Values{}
	lparams.Set("filter[locale]", locale)
	lparams.Set("fields[appInfoLocalizations]", "locale,name,subtitle,privacyPolicyUrl,privacyChoicesUrl,privacyPolicyText")
	lparams.Set("limit", "10")
	lresp, err := c.Do("GET", query(fmt.Sprintf("v1/appInfos/%s/appInfoLocalizations", current.AppInfoID), lparams), nil)
	if err != nil {
		return current
	}
	locs := items(lresp)
	if len(locs) == 0 {
		return current
	}
	current.AppInfoLocaleID = idOf(locs[0])
	a := attrs(locs[0])
	current.AppInfoAttrs["name"] = asString(a["name"])
	current.AppInfoAttrs["subtitle"] = asString(a["subtitle"])
	current.AppInfoAttrs["privacy_policy_url"] = asString(a["privacyPolicyUrl"])
	current.AppInfoAttrs["privacy_choices_url"] = asString(a["privacyChoicesUrl"])
	current.AppInfoAttrs["privacy_policy_text"] = asString(a["privacyPolicyText"])
	current.Available = true
	return current
}

func maskText(text string, values []string) string {
	if len(values) == 0 {
		return text
	}
	ordered := append([]string(nil), values...)
	sort.SliceStable(ordered, func(i, j int) bool { return len(ordered[i]) > len(ordered[j]) })
	for _, value := range ordered {
		if value != "" {
			text = strings.ReplaceAll(text, value, "[redacted]")
		}
	}
	return text
}

func applyPlan(plan *Plan, c Client) error {
	if plan.Blocked() {
		return fmt.Errorf("plan has errors; refusing to apply anything")
	}
	for _, entry := range plan.Entries {
		if entry.Action == nil {
			continue
		}
		if err := entry.Action.Run(c, plan.Context); err != nil {
			return fmt.Errorf("%s: %w", entry.Action.Description, err)
		}
	}
	return nil
}

func formatPlan(plan *Plan) string {
	var lines []string
	lines = append(lines, fmt.Sprintf("App %s (%s)", plan.AppName, plan.BundleID))
	lines = append(lines, "  Automated:")
	changes := 0
	for _, entry := range plan.Entries {
		label := map[string]string{"ok": "ok    ", "plan": "plan  ", "error": "error "}[entry.Status]
		if label == "" {
			label = entry.Status + " "
		}
		lines = append(lines, "    "+label+" "+entry.Text)
		if entry.Action != nil {
			changes++
		}
	}
	if len(plan.Manual) > 0 {
		lines = append(lines, "  Manual:")
		for _, step := range plan.Manual {
			lines = append(lines, fmt.Sprintf("    manual %s", step.Resource))
			lines = append(lines, fmt.Sprintf("           Current: %s", step.Current))
			lines = append(lines, fmt.Sprintf("           Desired: %s", step.Desired))
			lines = append(lines, fmt.Sprintf("           Where:   %s", step.Where))
			if step.Link != "" {
				lines = append(lines, fmt.Sprintf("           Link:    %s", step.Link))
			}
			if step.HelpTopic != "" {
				lines = append(lines, fmt.Sprintf("           Help:    asc help %s", step.HelpTopic))
			}
		}
	} else {
		lines = append(lines, "  Manual: none")
	}
	lines = append(lines, "")
	if plan.Blocked() {
		lines = append(lines, "Errors block apply; fix them before retrying.")
	} else if changes > 0 {
		lines = append(lines, fmt.Sprintf("%d automated change(s) planned. Re-run with --apply to make them.", changes))
	} else {
		lines = append(lines, "No automated changes: App Store Connect matches the config.")
	}
	return maskText(strings.Join(lines, "\n"), plan.mask)
}
