package main

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type uploader interface {
	Upload(method, uploadURL string, headers map[string]string, body []byte) error
}

func maskSecret(v string) string {
	if v == "" {
		return "(empty)"
	}
	return "(set)"
}

func scalarString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case nil:
		return ""
	default:
		return fmt.Sprint(t)
	}
}

func appInfoLocalizationFields(metadata map[string]ScalarString) map[string]any {
	apiKeys := map[string]string{
		"subtitle": "subtitle", "privacy_policy_url": "privacyPolicyUrl",
		"privacy_choices_url": "privacyChoicesUrl",
		"privacy_policy_text": "privacyPolicyText",
	}
	out := map[string]any{}
	for key, desired := range metadata {
		if apiKey, ok := apiKeys[key]; ok {
			out[apiKey] = string(desired)
		}
	}
	return out
}

func versionLocalizationFields(metadata map[string]ScalarString) map[string]any {
	apiKeys := map[string]string{
		"description": "description", "keywords": "keywords",
		"marketing_url": "marketingUrl", "promotional_text": "promotionalText",
		"support_url": "supportUrl", "whats_new": "whatsNew",
	}
	out := map[string]any{}
	for key, desired := range metadata {
		if apiKey, ok := apiKeys[key]; ok {
			out[apiKey] = string(desired)
		}
	}
	return out
}

func diffAttrs(current map[string]string, desired map[string]any) map[string]any {
	changes := map[string]any{}
	for key, raw := range desired {
		want := scalarString(raw)
		if current[key] != want {
			changes[key] = raw
		}
	}
	return changes
}

func changeSummary(changes map[string]any) string {
	keys := sortedKeys(changes)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s=%q", key, scalarString(changes[key])))
	}
	return strings.Join(parts, ", ")
}

func findVersionLocalizationID(c Client, versionID, locale string) (string, map[string]string, error) {
	params := url.Values{}
	params.Set("filter[locale]", locale)
	params.Set("fields[appStoreVersionLocalizations]", "locale,description,keywords,marketingUrl,promotionalText,supportUrl,whatsNew")
	params.Set("limit", "10")
	resp, err := c.Do("GET", query(fmt.Sprintf("v1/appStoreVersions/%s/appStoreVersionLocalizations", versionID), params), nil)
	if err != nil {
		return "", nil, err
	}
	locs := items(resp)
	if len(locs) == 0 {
		return "", map[string]string{}, nil
	}
	a := attrs(locs[0])
	current := map[string]string{
		"description": asString(a["description"]), "keywords": asString(a["keywords"]),
		"marketingUrl": asString(a["marketingUrl"]), "promotionalText": asString(a["promotionalText"]),
		"supportUrl": asString(a["supportUrl"]), "whatsNew": asString(a["whatsNew"]),
	}
	return idOf(locs[0]), current, nil
}

func findAppInfoLocalizationID(c Client, appInfoID, locale string) (string, map[string]string, error) {
	params := url.Values{}
	params.Set("filter[locale]", locale)
	params.Set("fields[appInfoLocalizations]", "locale,name,subtitle,privacyPolicyUrl,privacyChoicesUrl,privacyPolicyText")
	params.Set("limit", "10")
	resp, err := c.Do("GET", query(fmt.Sprintf("v1/appInfos/%s/appInfoLocalizations", appInfoID), params), nil)
	if err != nil {
		return "", nil, err
	}
	locs := items(resp)
	if len(locs) == 0 {
		return "", map[string]string{}, nil
	}
	a := attrs(locs[0])
	current := map[string]string{
		"name": asString(a["name"]), "subtitle": asString(a["subtitle"]),
		"privacyPolicyUrl":  asString(a["privacyPolicyUrl"]),
		"privacyChoicesUrl": asString(a["privacyChoicesUrl"]),
		"privacyPolicyText": asString(a["privacyPolicyText"]),
	}
	return idOf(locs[0]), current, nil
}

func planAppMetadata(plan *Plan, app AppConfig, appID string, current MetadataCurrent) {
	recognized := appInfoLocalizationFields(app.Metadata)
	// Custom metadata keys remain manual steps.
	for _, key := range sortedKeys(app.Metadata) {
		if _, ok := appMetadataKeys[key]; ok {
			continue
		}
		desired := string(app.Metadata[key])
		location := fmt.Sprintf("App Store Connect > %s > App Information > metadata.%s (set manually; no API mapping)", app.AppStoreName, key)
		plan.AddManual("app > metadata."+key, "", desired, location,
			fmt.Sprintf("https://appstoreconnect.apple.com/apps/%s/appinfo", appID), "metadata")
	}
	if len(recognized) == 0 {
		return
	}
	apiCurrent := map[string]string{
		"subtitle": current.AppInfoAttrs["subtitle"], "name": current.AppInfoAttrs["name"],
		"privacyPolicyUrl":  current.AppInfoAttrs["privacy_policy_url"],
		"privacyChoicesUrl": current.AppInfoAttrs["privacy_choices_url"],
		"privacyPolicyText": current.AppInfoAttrs["privacy_policy_text"],
	}
	changes := diffAttrs(apiCurrent, recognized)
	if len(changes) == 0 {
		plan.Entries = append(plan.Entries, Entry{Status: "ok", Text: fmt.Sprintf("app metadata (%s) matches", app.PrimaryLocale)})
		return
	}
	infoID := current.AppInfoID
	locale := app.PrimaryLocale
	locID := current.AppInfoLocaleID
	name := app.AppStoreName
	desired := cloneAnyMap(recognized)
	changesCopy := cloneAnyMap(changes)
	desc := fmt.Sprintf("update app metadata for %s (%s)", app.PrimaryLocale, changeSummary(changes))
	action := &Action{Kind: "update_app_info_localization", Description: desc, Run: func(c Client, context *PlanContext) error {
		id := locID
		if id == "" {
			var err error
			id, _, err = findAppInfoLocalizationID(c, infoID, locale)
			if err != nil {
				return err
			}
		}
		if id == "" {
			body := map[string]any{"data": map[string]any{
				"type":          "appInfoLocalizations",
				"attributes":    map[string]any{"locale": locale, "name": name},
				"relationships": map[string]any{"appInfo": map[string]any{"data": map[string]any{"type": "appInfos", "id": infoID}}},
			}}
			for k, v := range desired {
				body["data"].(map[string]any)["attributes"].(map[string]any)[k] = v
			}
			_, err := c.Do("POST", "v1/appInfoLocalizations", body)
			return err
		}
		_, err := c.Do("PATCH", fmt.Sprintf("v1/appInfoLocalizations/%s", id), map[string]any{
			"data": map[string]any{"type": "appInfoLocalizations", "id": id, "attributes": changesCopy},
		})
		return err
	}}
	plan.Entries = append(plan.Entries, Entry{Status: "plan", Text: desc, Action: action})
}

func planVersionMetadata(plan *Plan, app AppConfig, appID, versionID, vkey, versionString, locale, title string,
	metadata map[string]ScalarString, current MetadataCurrent, baseDir string) {
	recognized := versionLocalizationFields(metadata)
	copyright := ""
	if raw, ok := metadata["copyright"]; ok {
		copyright = string(raw)
	}
	if versionID == "" {
		// Handled by the create_version action attributes.
		copyright = ""
	} else if copyright != current.Copyright {
		desired := copyright
		vid := versionID
		desc := fmt.Sprintf("set %s copyright to %q", title, desired)
		if current.Copyright == "" {
			desc = fmt.Sprintf("set %s copyright to %q", title, desired)
		}
		action := &Action{Kind: "update_version", Description: desc, Run: func(c Client, context *PlanContext) error {
			_, err := c.Do("PATCH", fmt.Sprintf("v1/appStoreVersions/%s", vid), map[string]any{
				"data": map[string]any{"type": "appStoreVersions", "id": vid,
					"attributes": map[string]any{"copyright": desired}},
			})
			return err
		}}
		plan.Entries = append(plan.Entries, Entry{Status: "plan", Text: desc, Action: action})
	}
	for _, key := range sortedKeys(metadata) {
		if key == "copyright" {
			continue
		}
		if _, ok := versionMetadataKeys[key]; ok {
			continue
		}
		desired := string(metadata[key])
		link := fmt.Sprintf("https://appstoreconnect.apple.com/apps/%s/distribution/ios/version/%s", appID, versionString)
		if _, ok := appMetadataKeys[key]; ok {
			label := key
			switch key {
			case "subtitle":
				label = "Subtitle"
			case "privacy_policy_url":
				label = "Privacy Policy URL"
			case "privacy_choices_url":
				label = "Privacy Choices URL"
			case "privacy_policy_text":
				label = "Privacy Policy Text"
			}
			currentValue := current.AppInfoAttrs[key]
			location := fmt.Sprintf("App Store Connect > %s > App Information > %s > %s (configure under app.metadata to automate)", app.AppStoreName, locale, label)
			plan.AddManual(fmt.Sprintf("version %s > metadata.%s", versionString, key), currentValue, desired, location,
				fmt.Sprintf("https://appstoreconnect.apple.com/apps/%s/appinfo", appID), "metadata")
			continue
		}
		location := fmt.Sprintf("App Store Connect > %s > %s > metadata.%s (set manually; no API mapping)", app.AppStoreName, title, key)
		plan.AddManual(fmt.Sprintf("version %s > metadata.%s", versionString, key), "", desired, location, link, "metadata")
	}
	if len(recognized) == 0 {
		return
	}
	apiCurrent := map[string]string{
		"description": current.VersionAttrs["description"], "keywords": current.VersionAttrs["keywords"],
		"marketingUrl":    current.VersionAttrs["marketing_url"],
		"promotionalText": current.VersionAttrs["promotional_text"],
		"supportUrl":      current.VersionAttrs["support_url"],
		"whatsNew":        current.VersionAttrs["whats_new"],
	}
	changes := diffAttrs(apiCurrent, recognized)
	if len(changes) == 0 && versionID != "" && current.Available {
		plan.Entries = append(plan.Entries, Entry{Status: "ok", Text: fmt.Sprintf("%s localization %s matches", title, locale)})
		return
	}
	desired := cloneAnyMap(recognized)
	changesCopy := cloneAnyMap(changes)
	desc := fmt.Sprintf("update %s localization %s (%s)", title, locale, changeSummary(changes))
	if len(changes) == 0 {
		desc = fmt.Sprintf("create %s localization %s", title, locale)
	}
	action := &Action{Kind: "update_version_localization", Description: desc, Run: func(c Client, context *PlanContext) error {
		vid := versionID
		if vid == "" {
			vid = context.Versions[vkey]
		}
		if vid == "" {
			return fmt.Errorf("no version id for %s", title)
		}
		id, _, err := findVersionLocalizationID(c, vid, locale)
		if err != nil {
			return err
		}
		if id == "" {
			attrs := map[string]any{"locale": locale}
			for k, v := range desired {
				attrs[k] = v
			}
			_, err := c.Do("POST", "v1/appStoreVersionLocalizations", map[string]any{"data": map[string]any{
				"type": "appStoreVersionLocalizations", "attributes": attrs,
				"relationships": map[string]any{"appStoreVersion": map[string]any{"data": map[string]any{"type": "appStoreVersions", "id": vid}}},
			}})
			return err
		}
		_, err = c.Do("PATCH", fmt.Sprintf("v1/appStoreVersionLocalizations/%s", id), map[string]any{
			"data": map[string]any{"type": "appStoreVersionLocalizations", "id": id, "attributes": changesCopy},
		})
		return err
	}}
	plan.Entries = append(plan.Entries, Entry{Status: "plan", Text: desc, Action: action})
}

func cloneAnyMap(m map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

var categoryFields = []struct {
	yaml    string
	api     string
	pointer func(*CategoriesConfig) string
}{
	{"primary", "primaryCategory", func(c *CategoriesConfig) string { return c.Primary }},
	{"primary_subcategory_one", "primarySubcategoryOne", func(c *CategoriesConfig) string { return c.PrimarySubcategoryOne }},
	{"primary_subcategory_two", "primarySubcategoryTwo", func(c *CategoriesConfig) string { return c.PrimarySubcategoryTwo }},
	{"secondary", "secondaryCategory", func(c *CategoriesConfig) string { return c.Secondary }},
	{"secondary_subcategory_one", "secondarySubcategoryOne", func(c *CategoriesConfig) string { return c.SecondarySubcategoryOne }},
	{"secondary_subcategory_two", "secondarySubcategoryTwo", func(c *CategoriesConfig) string { return c.SecondarySubcategoryTwo }},
}

func readCategories(c Client, appInfoID string) (map[string]string, error) {
	fields := []string{"primaryCategory", "primarySubcategoryOne", "primarySubcategoryTwo",
		"secondaryCategory", "secondarySubcategoryOne", "secondarySubcategoryTwo"}
	out := map[string]string{}
	for _, field := range fields {
		resp, err := c.Do("GET", fmt.Sprintf("v1/appInfos/%s/relationships/%s", appInfoID, field), nil)
		if err != nil {
			if isNotFound(err) {
				continue
			}
			return nil, err
		}
		if data, ok := resp["data"].(map[string]any); ok && data != nil {
			out[field] = idOf(data)
		}
	}
	return out, nil
}

func planCategories(plan *Plan, app AppConfig, current MetadataCurrent) {
	if app.Categories == nil || current.AppInfoID == "" {
		return
	}
	cur, err := readCategories(planClient, current.AppInfoID)
	if err != nil {
		plan.Entries = append(plan.Entries, Entry{Status: "error", Text: fmt.Sprintf("reading categories: %v", err)})
		return
	}
	rels := map[string]any{}
	var parts []string
	for _, f := range categoryFields {
		desired := f.pointer(app.Categories)
		if desired == "" || desired == cur[f.api] {
			continue
		}
		rels[f.api] = map[string]any{"data": map[string]any{"type": "appCategories", "id": desired}}
		parts = append(parts, fmt.Sprintf("%s=%s", f.yaml, desired))
	}
	if len(rels) == 0 {
		plan.Entries = append(plan.Entries, Entry{Status: "ok", Text: "app categories match"})
		return
	}
	desc := "set app categories (" + strings.Join(parts, ", ") + ")"
	infoID := current.AppInfoID
	action := &Action{Kind: "update_categories", Description: desc, Run: func(c Client, context *PlanContext) error {
		_, err := c.Do("PATCH", fmt.Sprintf("v1/appInfos/%s", infoID), map[string]any{
			"data": map[string]any{"type": "appInfos", "id": infoID, "relationships": rels},
		})
		return err
	}}
	plan.Entries = append(plan.Entries, Entry{Status: "plan", Text: desc, Action: action})
}

func planAgeRating(plan *Plan, app AppConfig, current MetadataCurrent) {
	if len(app.AgeRating) == 0 || current.AppInfoID == "" {
		return
	}
	params := url.Values{}
	resp, err := c_get(planClient, query(fmt.Sprintf("v1/appInfos/%s/ageRatingDeclaration", current.AppInfoID), params))
	if err != nil {
		plan.Entries = append(plan.Entries, Entry{Status: "error", Text: fmt.Sprintf("reading age rating: %v", err)})
		return
	}
	item, ok := dataObject(resp)
	if !ok {
		plan.Entries = append(plan.Entries, Entry{Status: "error", Text: "age rating declaration is missing"})
		return
	}
	declID := idOf(item)
	cur := attrs(item)
	changes := map[string]any{}
	for key, raw := range app.AgeRating {
		apiKey, _ := ageRatingAPIKey(key)
		if _, isBool := ageRatingBoolKeys[key]; isBool {
			if currentVal, present := cur[apiKey]; !present || currentVal == nil || asBool(currentVal) != raw.(bool) {
				changes[apiKey] = raw
			}
		} else if currentVal, present := cur[apiKey]; !present || currentVal == nil || asString(currentVal) != raw.(string) {
			changes[apiKey] = raw
		}
	}
	if len(changes) == 0 {
		plan.Entries = append(plan.Entries, Entry{Status: "ok", Text: "age rating declaration matches"})
		return
	}
	desc := fmt.Sprintf("update age rating declaration (%s)", changeSummary(changes))
	claims := cloneAnyMap(changes)
	id := declID
	action := &Action{Kind: "update_age_rating", Description: desc, Run: func(c Client, context *PlanContext) error {
		_, err := c.Do("PATCH", fmt.Sprintf("v1/ageRatingDeclarations/%s", id), map[string]any{
			"data": map[string]any{"type": "ageRatingDeclarations", "id": id, "attributes": claims},
		})
		return err
	}}
	plan.Entries = append(plan.Entries, Entry{Status: "plan", Text: desc, Action: action})
}

// c_get is a small indirection so helpers can be tested and keeps call sites tidy.
func c_get(c Client, path string) (map[string]any, error) { return c.Do("GET", path, nil) }

// planClient is set by buildPlan while computing a plan so helper functions can
// read related resources without threading the client everywhere. It is only
// used synchronously during plan construction.
var planClient Client

func planReviewDetails(plan *Plan, app AppConfig, versionID, vkey, title string, rd *ReviewDetailsConfig) {
	if rd == nil || versionID == "" {
		return
	}
	resp, err := planClient.Do("GET", fmt.Sprintf("v1/appStoreVersions/%s/appStoreReviewDetail", versionID), nil)
	if err != nil {
		if isNotFound(err) {
			plan.Entries = append(plan.Entries, Entry{Status: "error", Text: fmt.Sprintf("reading %s review details: %v", title, err)})
		} else {
			plan.Entries = append(plan.Entries, Entry{Status: "error", Text: fmt.Sprintf("reading %s review details: %v", title, err)})
		}
		return
	}
	currentAttrs := map[string]string{}
	detailID := ""
	if item, ok := dataObject(resp); ok && item != nil {
		detailID = idOf(item)
		a := attrs(item)
		currentAttrs["contactFirstName"] = asString(a["contactFirstName"])
		currentAttrs["contactLastName"] = asString(a["contactLastName"])
		currentAttrs["contactPhone"] = asString(a["contactPhone"])
		currentAttrs["contactEmail"] = asString(a["contactEmail"])
		currentAttrs["demoAccountName"] = asString(a["demoAccountName"])
		currentAttrs["demoAccountPassword"] = asString(a["demoAccountPassword"])
		if a["demoAccountRequired"] != nil {
			currentAttrs["demoAccountRequired"] = strconv.FormatBool(asBool(a["demoAccountRequired"]))
		}
		currentAttrs["notes"] = asString(a["notes"])
	}
	desired := map[string]any{}
	if rd.ContactFirstName != "" {
		desired["contactFirstName"] = rd.ContactFirstName
	}
	if rd.ContactLastName != "" {
		desired["contactLastName"] = rd.ContactLastName
	}
	if rd.ContactPhone != "" {
		desired["contactPhone"] = rd.ContactPhone
	}
	if rd.ContactEmail != "" {
		desired["contactEmail"] = rd.ContactEmail
	}
	if rd.DemoAccountName != "" {
		desired["demoAccountName"] = rd.DemoAccountName
	}
	if rd.DemoAccountPassword != "" {
		desired["demoAccountPassword"] = rd.DemoAccountPassword
	}
	if rd.DemoAccountRequired != nil {
		desired["demoAccountRequired"] = *rd.DemoAccountRequired
	}
	if rd.Notes != "" {
		desired["notes"] = rd.Notes
	}
	changes := map[string]any{}
	for key, raw := range desired {
		current := currentAttrs[key]
		if key == "demoAccountPassword" {
			if current != scalarString(raw) {
				changes[key] = raw
			}
			continue
		}
		if key == "demoAccountRequired" {
			if current != strconv.FormatBool(asBool(raw)) {
				changes[key] = raw
			}
			continue
		}
		if current != scalarString(raw) {
			changes[key] = raw
		}
	}
	if len(changes) == 0 {
		plan.Entries = append(plan.Entries, Entry{Status: "ok", Text: fmt.Sprintf("%s review details match", title)})
		return
	}
	summaryChanges := cloneAnyMap(changes)
	if _, ok := summaryChanges["demoAccountPassword"]; ok {
		summaryChanges["demoAccountPassword"] = "(set)"
	}
	desc := fmt.Sprintf("update %s review details (%s)", title, changeSummary(summaryChanges))
	claims := cloneAnyMap(changes)
	id := detailID
	action := &Action{Kind: "update_review_details", Description: desc, Run: func(c Client, context *PlanContext) error {
		if id == "" {
			attrs := cloneAnyMap(claims)
			_, err := c.Do("POST", "v1/appStoreReviewDetails", map[string]any{"data": map[string]any{
				"type": "appStoreReviewDetails", "attributes": attrs,
				"relationships": map[string]any{"appStoreVersion": map[string]any{"data": map[string]any{"type": "appStoreVersions", "id": versionID}}},
			}})
			return err
		}
		_, err := c.Do("PATCH", fmt.Sprintf("v1/appStoreReviewDetails/%s", id), map[string]any{
			"data": map[string]any{"type": "appStoreReviewDetails", "id": id, "attributes": claims},
		})
		return err
	}}
	plan.Entries = append(plan.Entries, Entry{Status: "plan", Text: desc, Action: action})
}

func attrsOrNil(resp map[string]any) map[string]any {
	if item, ok := dataObject(resp); ok && item != nil {
		return attrs(item)
	}
	return map[string]any{}
}

func planExportCompliance(plan *Plan, app AppConfig, appID string) {
	if app.ExportCompliance == nil {
		return
	}
	params := url.Values{}
	params.Set("filter[app]", appID)
	params.Set("limit", "10")
	resp, err := planClient.Do("GET", query("v1/appEncryptionDeclarations", params), nil)
	if err != nil {
		plan.Entries = append(plan.Entries, Entry{Status: "error", Text: fmt.Sprintf("reading export compliance: %v", err)})
		return
	}
	desired := app.ExportCompliance
	if len(items(resp)) > 0 {
		a := attrs(items(resp)[0])
		same := asString(a["appDescription"]) == desired.AppDescription &&
			asBool(a["containsProprietaryCryptography"]) == desired.ContainsProprietaryCryptography &&
			asBool(a["containsThirdPartyCryptography"]) == desired.ContainsThirdPartyCryptography &&
			asBool(a["availableOnFrenchStore"]) == desired.AvailableOnFrenchStore
		if same {
			plan.Entries = append(plan.Entries, Entry{Status: "ok", Text: "export compliance declaration matches"})
			return
		}
		plan.AddManual("app > export_compliance", asString(a["appDescription"]), desired.AppDescription,
			"App Store Connect > App Information > App Encryption Documentation (existing declarations cannot be edited via API)",
			fmt.Sprintf("https://appstoreconnect.apple.com/apps/%s/appinfo", appID), "api-fields")
		return
	}
	desc := "create export compliance declaration"
	attrsMap := map[string]any{
		"appDescription":                  desired.AppDescription,
		"containsProprietaryCryptography": desired.ContainsProprietaryCryptography,
		"containsThirdPartyCryptography":  desired.ContainsThirdPartyCryptography,
		"availableOnFrenchStore":          desired.AvailableOnFrenchStore,
	}
	action := &Action{Kind: "create_encryption_declaration", Description: desc, Run: func(c Client, context *PlanContext) error {
		_, err := c.Do("POST", "v1/appEncryptionDeclarations", map[string]any{"data": map[string]any{
			"type": "appEncryptionDeclarations", "attributes": attrsMap,
			"relationships": map[string]any{"app": map[string]any{"data": map[string]any{"type": "apps", "id": appID}}},
		}})
		return err
	}}
	plan.Entries = append(plan.Entries, Entry{Status: "plan", Text: desc, Action: action})
}

type remoteScreenshot struct {
	ID       string
	FileName string
	Checksum string
	State    string
	Errors   string
}

type desiredScreenshot struct {
	FileName string
	Checksum string
	Size     int
	Data     []byte
	Path     string
	Remote   bool
}

func screenshotStateText(a map[string]any) (string, string) {
	state := asMap(a["assetDeliveryState"])
	s := asString(state["state"])
	var errs []string
	for _, raw := range asList(state["errors"]) {
		e := asMap(raw)
		errs = append(errs, fmt.Sprintf("%s: %s", asString(e["code"]), asString(e["description"])))
	}
	return s, strings.Join(errs, "; ")
}

func readScreenshotSets(c Client, locID string) (map[string]string, map[string][]remoteScreenshot, error) {
	params := url.Values{}
	params.Set("limit", "50")
	params.Set("fields[appScreenshotSets]", "screenshotDisplayType")
	resp, err := c.Do("GET", query(fmt.Sprintf("v1/appStoreVersionLocalizations/%s/appScreenshotSets", locID), params), nil)
	if err != nil {
		return nil, nil, err
	}
	sets := map[string]string{}
	shots := map[string][]remoteScreenshot{}
	for _, set := range items(resp) {
		display := asString(attrs(set)["screenshotDisplayType"])
		setID := idOf(set)
		sets[display] = setID
		p := url.Values{}
		p.Set("limit", "50")
		p.Set("fields[appScreenshots]", "fileName,fileSize,sourceFileChecksum,assetDeliveryState,uploadOperations")
		sresp, err := c.Do("GET", query(fmt.Sprintf("v1/appScreenshotSets/%s/appScreenshots", setID), p), nil)
		if err != nil {
			return nil, nil, err
		}
		for _, shot := range items(sresp) {
			a := attrs(shot)
			state, errs := screenshotStateText(a)
			shots[display] = append(shots[display], remoteScreenshot{
				ID: idOf(shot), FileName: asString(a["fileName"]),
				Checksum: asString(a["sourceFileChecksum"]), State: state, Errors: errs,
			})
		}
	}
	return sets, shots, nil
}

func resolveScreenshots(configBaseDir string, desired map[string][]ScreenshotConfig) (map[string][]desiredScreenshot, error) {
	out := map[string][]desiredScreenshot{}
	for display, itemsList := range desired {
		for _, item := range itemsList {
			if item.Path == "" && item.FileName != "" {
				out[display] = append(out[display], desiredScreenshot{
					FileName: item.FileName, Checksum: strings.ToLower(item.Checksum), Remote: true,
				})
				continue
			}
			path := item.Path
			if !filepath.IsAbs(path) {
				path = filepath.Join(configBaseDir, path)
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return nil, fmt.Errorf("screenshot %s: cannot read %s", display, item.Path)
			}
			sum := md5.Sum(raw)
			out[display] = append(out[display], desiredScreenshot{
				FileName: filepath.Base(item.Path), Checksum: hex.EncodeToString(sum[:]),
				Size: len(raw), Data: raw, Path: item.Path,
			})
		}
	}
	return out, nil
}

func screenshotMatches(existing remoteScreenshot, want desiredScreenshot) bool {
	if existing.State != "COMPLETE" {
		return false
	}
	if want.Remote {
		if want.Checksum != "" && strings.EqualFold(existing.Checksum, want.Checksum) {
			return true
		}
		return strings.EqualFold(existing.FileName, want.FileName)
	}
	if existing.Checksum != "" {
		return strings.EqualFold(existing.Checksum, want.Checksum)
	}
	return existing.FileName == want.FileName
}

func planScreenshots(plan *Plan, app AppConfig, versionID, vkey, title, locale, baseDir string,
	desiredRaw map[string][]ScreenshotConfig, current MetadataCurrent) {
	if len(desiredRaw) == 0 {
		return
	}
	desired, err := resolveScreenshots(baseDir, desiredRaw)
	if err != nil {
		plan.Entries = append(plan.Entries, Entry{Status: "error", Text: err.Error()})
		return
	}
	displayTypes := sortedKeys(desired)
	// Determine current state when a localization exists.
	currentShots := map[string][]remoteScreenshot{}
	if versionID != "" && current.VersionLocaleID != "" {
		_, currentShots, err = readScreenshotSets(planClient, current.VersionLocaleID)
		if err != nil {
			plan.Entries = append(plan.Entries, Entry{Status: "error", Text: fmt.Sprintf("reading screenshots: %v", err)})
			return
		}
	}
	for _, display := range displayTypes {
		wantList := desired[display]
		existing := currentShots[display]
		matched := make([]bool, len(existing))
		var missing []desiredScreenshot
		for _, want := range wantList {
			found := false
			for i, ex := range existing {
				if matched[i] {
					continue
				}
				if screenshotMatches(ex, want) {
					matched[i] = true
					found = true
					break
				}
			}
			if !found {
				if want.Remote {
					plan.Entries = append(plan.Entries, Entry{
						Status: "error",
						Text:   fmt.Sprintf("screenshot %s/%s is not present or not COMPLETE in App Store Connect; provide a local path to upload it", display, want.FileName),
					})
					return
				}
				missing = append(missing, want)
			}
		}
		var extras []remoteScreenshot
		for i, ex := range existing {
			if !matched[i] {
				extras = append(extras, ex)
			}
		}
		// Local files with the same name but a new checksum replace the old asset.
		var replace []remoteScreenshot
		var uploads []desiredScreenshot
		for _, want := range missing {
			var conflict *remoteScreenshot
			for i := range extras {
				if extras[i].FileName == want.FileName {
					conflict = &extras[i]
					break
				}
			}
			if conflict != nil {
				replace = append(replace, *conflict)
				for i := range extras {
					if extras[i].ID == conflict.ID {
						extras = append(extras[:i], extras[i+1:]...)
						break
					}
				}
			}
			uploads = append(uploads, want)
		}
		if len(uploads) == 0 && len(extras) == 0 && len(replace) == 0 {
			plan.Entries = append(plan.Entries, Entry{Status: "ok", Text: fmt.Sprintf("screenshots %s for %s match (%d image(s))", display, locale, len(wantList))})
			continue
		}
		var parts []string
		if len(replace) > 0 {
			parts = append(parts, fmt.Sprintf("replace %d", len(replace)))
		}
		if len(uploads) > 0 {
			parts = append(parts, fmt.Sprintf("upload %d", len(uploads)))
		}
		if len(extras) > 0 {
			parts = append(parts, fmt.Sprintf("remove %d no longer configured", len(extras)))
		}
		desc := fmt.Sprintf("sync screenshots %s for %s (%s)", display, locale, strings.Join(parts, ", "))
		// Actions capture copies so later mutations of slices cannot affect them.
		deleteIDs := make([]string, 0, len(replace)+len(extras))
		for _, r := range replace {
			deleteIDs = append(deleteIDs, r.ID)
		}
		for _, e := range extras {
			deleteIDs = append(deleteIDs, e.ID)
		}
		toUpload := append([]desiredScreenshot(nil), uploads...)
		displayCopy := display
		action := &Action{Kind: "sync_screenshots", Description: desc, Run: func(c Client, context *PlanContext) error {
			return runScreenshotSync(c, context, versionID, vkey, locale, displayCopy, toUpload, deleteIDs)
		}}
		plan.Entries = append(plan.Entries, Entry{Status: "plan", Text: desc, Action: action})
	}
}

func ensureScreenshotSet(c Client, versionID, locale, display string) (string, error) {
	id, _, err := findVersionLocalizationID(c, versionID, locale)
	if err != nil {
		return "", err
	}
	if id == "" {
		resp, err := c.Do("POST", "v1/appStoreVersionLocalizations", map[string]any{"data": map[string]any{
			"type": "appStoreVersionLocalizations", "attributes": map[string]any{"locale": locale},
			"relationships": map[string]any{"appStoreVersion": map[string]any{"data": map[string]any{"type": "appStoreVersions", "id": versionID}}},
		}})
		if err != nil {
			return "", err
		}
		created, ok := dataObject(resp)
		if !ok {
			return "", fmt.Errorf("creating localization %s returned no id", locale)
		}
		id = idOf(created)
	}
	sets, _, err := readScreenshotSets(c, id)
	if err != nil {
		return "", err
	}
	if setID := sets[display]; setID != "" {
		return setID, nil
	}
	resp, err := c.Do("POST", "v1/appScreenshotSets", map[string]any{"data": map[string]any{
		"type":       "appScreenshotSets",
		"attributes": map[string]any{"screenshotDisplayType": display},
		"relationships": map[string]any{
			"appStoreVersionLocalization": map[string]any{"data": map[string]any{"type": "appStoreVersionLocalizations", "id": id}},
		},
	}})
	if err != nil {
		return "", err
	}
	created, ok := dataObject(resp)
	if !ok {
		return "", fmt.Errorf("creating screenshot set %s returned no id", display)
	}
	return idOf(created), nil
}

func runScreenshotSync(c Client, context *PlanContext, versionID, vkey, locale, display string, uploads []desiredScreenshot, deleteIDs []string) error {
	vid := versionID
	if vid == "" && context != nil {
		vid = context.Versions[vkey]
	}
	if vid == "" {
		return fmt.Errorf("no version id for screenshots %s", display)
	}
	setID, err := ensureScreenshotSet(c, vid, locale, display)
	if err != nil {
		return err
	}
	for _, id := range deleteIDs {
		if _, err := c.Do("DELETE", fmt.Sprintf("v1/appScreenshots/%s", id), nil); err != nil {
			return err
		}
	}
	for _, up := range uploads {
		if err := uploadScreenshot(c, setID, display, up); err != nil {
			return err
		}
	}
	return nil
}

func uploadScreenshot(c Client, setID, display string, want desiredScreenshot) error {
	resp, err := c.Do("POST", "v1/appScreenshots", map[string]any{"data": map[string]any{
		"type":          "appScreenshots",
		"attributes":    map[string]any{"fileSize": want.Size, "fileName": want.FileName},
		"relationships": map[string]any{"appScreenshotSet": map[string]any{"data": map[string]any{"type": "appScreenshotSets", "id": setID}}},
	}})
	if err != nil {
		return fmt.Errorf("create screenshot %s/%s: %w", display, want.FileName, err)
	}
	item, ok := dataObject(resp)
	if !ok {
		return fmt.Errorf("creating screenshot %s/%s returned no id", display, want.FileName)
	}
	id := idOf(item)
	ops := asList(attrs(item)["uploadOperations"])
	if len(ops) == 0 {
		// Fetch the upload operations if the create response omitted them.
		getResp, err := c.Do("GET", fmt.Sprintf("v1/appScreenshots/%s?fields[appScreenshots]=uploadOperations,assetDeliveryState", id), nil)
		if err != nil {
			return err
		}
		if got, ok := dataObject(getResp); ok {
			ops = asList(attrs(got)["uploadOperations"])
		}
	}
	if len(ops) == 0 {
		return fmt.Errorf("screenshot %s/%s has no upload operations", display, want.FileName)
	}
	up, ok := c.(uploader)
	if !ok {
		return fmt.Errorf("client does not support raw uploads")
	}
	for _, raw := range ops {
		op := asMap(raw)
		method := asString(op["method"])
		if method == "" {
			method = "PUT"
		}
		uploadURL := asString(op["url"])
		offset := int(asFloat(op["offset"]))
		length := int(asFloat(op["length"]))
		if length == 0 {
			length = len(want.Data)
		}
		if offset < 0 || offset+length > len(want.Data) {
			return fmt.Errorf("screenshot %s upload operation range %d+%d exceeds file size %d", want.FileName, offset, length, len(want.Data))
		}
		headers := map[string]string{}
		for _, h := range asList(op["requestHeaders"]) {
			hm := asMap(h)
			headers[asString(hm["name"])] = asString(hm["value"])
		}
		if err := up.Upload(method, uploadURL, headers, want.Data[offset:offset+length]); err != nil {
			return fmt.Errorf("upload screenshot %s/%s: %w", display, want.FileName, err)
		}
	}
	if _, err := c.Do("PATCH", fmt.Sprintf("v1/appScreenshots/%s", id), map[string]any{
		"data": map[string]any{"type": "appScreenshots", "id": id,
			"attributes": map[string]any{"sourceFileChecksum": want.Checksum, "uploaded": true}},
	}); err != nil {
		return fmt.Errorf("commit screenshot %s/%s: %w", display, want.FileName, err)
	}
	// Wait for Apple to finish processing the asset so a follow-up plan is clean.
	for attempt := 0; attempt < 30; attempt++ {
		getResp, err := c.Do("GET", fmt.Sprintf("v1/appScreenshots/%s?fields[appScreenshots]=assetDeliveryState", id), nil)
		if err != nil {
			return err
		}
		item, ok := dataObject(getResp)
		if !ok {
			break
		}
		state, errs := screenshotStateText(attrs(item))
		switch state {
		case "COMPLETE":
			return nil
		case "FAILED":
			return fmt.Errorf("screenshot %s/%s failed processing: %s", display, want.FileName, errs)
		}
		time.Sleep(time.Second)
	}
	return fmt.Errorf("screenshot %s/%s did not finish processing", display, want.FileName)
}

func asFloat(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case int:
		return float64(t)
	case int64:
		return float64(t)
	default:
		return 0
	}
}

// export helpers
func exportAppMetadataKeys() []string {
	return []string{"subtitle", "privacy_policy_url", "privacy_choices_url", "privacy_policy_text"}
}
func exportVersionMetadataKeys() []string {
	return []string{"description", "keywords", "marketing_url", "promotional_text", "support_url", "whats_new"}
}

func exportScreenshots(c Client, versionID, locale string, desired map[string][]ScreenshotConfig) (map[string][]ScreenshotConfig, error) {
	if len(desired) == 0 || versionID == "" {
		return nil, nil
	}
	locID, _, err := findVersionLocalizationID(c, versionID, locale)
	if err != nil || locID == "" {
		return nil, err
	}
	_, shots, err := readScreenshotSets(c, locID)
	if err != nil {
		return nil, err
	}
	out := map[string][]ScreenshotConfig{}
	for _, display := range sortedKeys(desired) {
		for _, shot := range shots[display] {
			out[display] = append(out[display], ScreenshotConfig{FileName: shot.FileName, Checksum: shot.Checksum})
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func exportReviewDetails(c Client, versionID string, desired *ReviewDetailsConfig) (*ReviewDetailsConfig, error) {
	if desired == nil || versionID == "" {
		return nil, nil
	}
	resp, err := c.Do("GET", fmt.Sprintf("v1/appStoreVersions/%s/appStoreReviewDetail", versionID), nil)
	if err != nil {
		return nil, err
	}
	item, ok := dataObject(resp)
	if !ok || item == nil {
		return nil, nil
	}
	a := attrs(item)
	out := &ReviewDetailsConfig{
		ContactFirstName: asString(a["contactFirstName"]), ContactLastName: asString(a["contactLastName"]),
		ContactPhone: asString(a["contactPhone"]), ContactEmail: asString(a["contactEmail"]),
		DemoAccountName: asString(a["demoAccountName"]), DemoAccountPassword: asString(a["demoAccountPassword"]),
		Notes: asString(a["notes"]),
	}
	if _, ok := a["demoAccountRequired"]; ok && a["demoAccountRequired"] != nil {
		v := asBool(a["demoAccountRequired"])
		out.DemoAccountRequired = &v
	}
	return out, nil
}

func exportCategories(c Client, appInfoID string, desired *CategoriesConfig) (*CategoriesConfig, error) {
	if desired == nil || appInfoID == "" {
		return nil, nil
	}
	cur, err := readCategories(c, appInfoID)
	if err != nil {
		return nil, err
	}
	return &CategoriesConfig{
		Primary: cur["primaryCategory"], PrimarySubcategoryOne: cur["primarySubcategoryOne"],
		PrimarySubcategoryTwo: cur["primarySubcategoryTwo"], Secondary: cur["secondaryCategory"],
		SecondarySubcategoryOne: cur["secondarySubcategoryOne"], SecondarySubcategoryTwo: cur["secondarySubcategoryTwo"],
	}, nil
}

func exportAgeRating(c Client, appInfoID string, desired map[string]any) (map[string]any, error) {
	if len(desired) == 0 || appInfoID == "" {
		return nil, nil
	}
	resp, err := c.Do("GET", fmt.Sprintf("v1/appInfos/%s/ageRatingDeclaration", appInfoID), nil)
	if err != nil {
		return nil, err
	}
	item, ok := dataObject(resp)
	if !ok || item == nil {
		return nil, nil
	}
	a := attrs(item)
	out := map[string]any{}
	for key := range desired {
		apiKey, _ := ageRatingAPIKey(key)
		if _, isBool := ageRatingBoolKeys[key]; isBool {
			out[key] = asBool(a[apiKey])
		} else {
			out[key] = asString(a[apiKey])
		}
	}
	return out, nil
}

func exportExportCompliance(c Client, appID string, desired *ExportComplianceConfig) (*ExportComplianceConfig, error) {
	if desired == nil {
		return nil, nil
	}
	params := url.Values{}
	params.Set("filter[app]", appID)
	params.Set("limit", "10")
	resp, err := c.Do("GET", query("v1/appEncryptionDeclarations", params), nil)
	if err != nil {
		return nil, err
	}
	if len(items(resp)) == 0 {
		return nil, nil
	}
	a := attrs(items(resp)[0])
	return &ExportComplianceConfig{
		AppDescription:                  asString(a["appDescription"]),
		ContainsProprietaryCryptography: asBool(a["containsProprietaryCryptography"]),
		ContainsThirdPartyCryptography:  asBool(a["containsThirdPartyCryptography"]),
		AvailableOnFrenchStore:          asBool(a["availableOnFrenchStore"]),
	}, nil
}

// keep sort imported for display types sorted keys generic use
var _ = sort.Strings
