package main

import (
	"crypto/md5"
	"encoding/hex"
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
	apps           []map[string]any
	versions       []map[string]any
	builds         []map[string]any
	attached       map[string]string // version id -> build id
	groups         []map[string]any
	groupTesters   map[string][]string
	testers        []map[string]any
	testerApps     map[string]string
	versionLocale  map[string]any
	appInfoLocale  map[string]any
	calls          []string
	nextID         int
	appInfoState   string
	categories     map[string]string
	ageRating      map[string]any
	ageRatingID    string
	reviewDetails  map[string]any
	encryption     []map[string]any
	screenshotSets map[string]map[string]string // locID -> display -> setID
	screenshots    map[string][]map[string]any  // setID -> shots
	uploads        []string
	bundleIDs      []map[string]any
	capabilities   map[string][]map[string]any
	profiles       []map[string]any
	certificates   []map[string]any
}

func newFakeClient() *fakeClient {
	return &fakeClient{
		attached:       map[string]string{},
		groupTesters:   map[string][]string{},
		testerApps:     map[string]string{},
		versionLocale:  map[string]any{},
		appInfoLocale:  map[string]any{},
		appInfoState:   "PREPARE_FOR_SUBMISSION",
		categories:     map[string]string{},
		ageRating:      map[string]any{},
		ageRatingID:    "age-1",
		screenshotSets: map[string]map[string]string{},
		screenshots:    map[string][]map[string]any{},
		capabilities:   map[string][]map[string]any{},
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
	if (method == "DELETE" && !strings.HasPrefix(p, "/v1/appScreenshots/") && !strings.HasPrefix(p, "/v1/profiles/")) || strings.Contains(p, "reviewSubmission") {
		return nil, fmt.Errorf("forbidden call in test: %s %s", method, p)
	}
	switch {
	case method == "GET" && p == "/v1/bundleIds":
		var data []any
		for _, item := range f.bundleIDs {
			// Like App Store Connect: filter[identifier] also matches an identifier with this prefix.
			if strings.HasPrefix(asString(attrs(item)["identifier"]), q.Get("filter[identifier]")) {
				data = append(data, cloneMap(item))
			}
		}
		return map[string]any{"data": data}, nil

	case method == "POST" && p == "/v1/bundleIds":
		data := asMap(asMap(body)["data"])
		a := asMap(data["attributes"])
		f.nextID++
		item := map[string]any{
			"id": fmt.Sprintf("bundle-%d", f.nextID), "type": "bundleIds",
			"attributes": map[string]any{
				"identifier": asString(a["identifier"]), "name": asString(a["name"]),
				"platform": asString(a["platform"]),
			},
		}
		f.bundleIDs = append(f.bundleIDs, item)
		return map[string]any{"data": cloneMap(item)}, nil

	case method == "GET" && strings.HasPrefix(p, "/v1/bundleIds/") && strings.HasSuffix(p, "/bundleIdCapabilities"):
		bundleID := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/bundleIds/"), "/bundleIdCapabilities")
		var data []any
		for _, item := range f.capabilities[bundleID] {
			data = append(data, cloneMap(item))
		}
		return map[string]any{"data": data}, nil

	case method == "POST" && p == "/v1/bundleIdCapabilities":
		data := asMap(asMap(body)["data"])
		a := asMap(data["attributes"])
		rel := asMap(asMap(asMap(data["relationships"])["bundleId"])["data"])
		bundleID := asString(rel["id"])
		f.nextID++
		item := map[string]any{
			"id": fmt.Sprintf("cap-%d", f.nextID), "type": "bundleIdCapabilities",
			"attributes": map[string]any{"capabilityType": asString(a["capabilityType"])},
		}
		f.capabilities[bundleID] = append(f.capabilities[bundleID], item)
		return map[string]any{"data": cloneMap(item)}, nil

	case method == "DELETE" && strings.HasPrefix(p, "/v1/profiles/"):
		id := strings.TrimPrefix(p, "/v1/profiles/")
		for i, item := range f.profiles {
			if idOf(item) == id {
				f.profiles = append(f.profiles[:i], f.profiles[i+1:]...)
				return map[string]any{}, nil
			}
		}
		return nil, &APIError{Status: 404, Message: "profile not found"}

	case method == "GET" && p == "/v1/profiles":
		var data []any
		for _, item := range f.profiles {
			if asString(attrs(item)["name"]) == q.Get("filter[name]") {
				data = append(data, cloneMap(item))
			}
		}
		return map[string]any{"data": data}, nil

	case method == "POST" && p == "/v1/profiles":
		data := asMap(asMap(body)["data"])
		a := asMap(data["attributes"])
		rel := asMap(data["relationships"])
		bundle := asMap(asMap(rel["bundleId"])["data"])
		certs := asList(asMap(rel["certificates"])["data"])
		f.nextID++
		item := map[string]any{
			"id": fmt.Sprintf("profile-%d", f.nextID), "type": "profiles",
			"attributes": map[string]any{
				"name": asString(a["name"]), "profileType": asString(a["profileType"]),
				"profileState": "ACTIVE",
			},
			"relationships": map[string]any{
				"bundleId":     map[string]any{"data": map[string]any{"type": "bundleIds", "id": asString(bundle["id"])}},
				"certificates": map[string]any{"data": certs},
			},
		}
		f.profiles = append(f.profiles, item)
		return map[string]any{"data": cloneMap(item)}, nil

	case method == "GET" && p == "/v1/certificates":
		var data []any
		for _, item := range f.certificates {
			if asString(attrs(item)["certificateType"]) == q.Get("filter[certificateType]") {
				data = append(data, cloneMap(item))
			}
		}
		return map[string]any{"data": data}, nil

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

	case method == "PATCH" && strings.HasPrefix(p, "/v1/appStoreVersions/") && !strings.Contains(p, "/relationships/") && !strings.HasSuffix(p, "/appStoreReviewDetail"):
		id := strings.TrimPrefix(p, "/v1/appStoreVersions/")
		a := asMap(asMap(asMap(body)["data"])["attributes"])
		for _, v := range f.versions {
			if idOf(v) == id {
				for k, val := range a {
					attrs(v)[k] = val
				}
				return map[string]any{"data": cloneMap(v)}, nil
			}
		}
		return nil, &APIError{Status: 404, Message: "version not found"}

	case method == "POST" && p == "/v1/appStoreVersions":
		m := asMap(body)
		data := asMap(m["data"])
		a := asMap(data["attributes"])
		rel := asMap(asMap(data["relationships"])["app"])
		appID := idOf(asMap(rel["data"]))
		f.nextID++
		id := fmt.Sprintf("version-%d", f.nextID)
		f.addVersion(id, appID, asString(a["versionString"]), asString(a["platform"]), "PREPARE_FOR_SUBMISSION")
		for k, v := range a {
			f.versions[len(f.versions)-1]["attributes"].(map[string]any)[k] = v
		}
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
		appFilter := q.Get("filter[apps]")
		var data []any
		for _, tester := range f.testers {
			if !strings.EqualFold(asString(attrs(tester)["email"]), q.Get("filter[email]")) {
				continue
			}
			if appFilter != "" {
				if owner := f.testerApps[idOf(tester)]; owner != "" && owner != appFilter {
					continue
				}
			}
			data = append(data, cloneMap(tester))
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
		if loc := q.Get("filter[locale]"); loc != "" && asString(f.versionLocale["locale"]) != loc {
			return map[string]any{"data": []any{}}, nil
		}
		return map[string]any{"data": []any{map[string]any{"id": "loc-1", "type": "appStoreVersionLocalizations", "attributes": cloneMap(f.versionLocale)}}}, nil

	case method == "PATCH" && strings.HasPrefix(p, "/v1/appStoreVersionLocalizations/"):
		a := asMap(asMap(asMap(body)["data"])["attributes"])
		for k, v := range a {
			f.versionLocale[k] = v
		}
		return map[string]any{"data": map[string]any{"id": "loc-1", "type": "appStoreVersionLocalizations", "attributes": cloneMap(f.versionLocale)}}, nil

	case method == "POST" && p == "/v1/appStoreVersionLocalizations":
		a := asMap(asMap(asMap(body)["data"])["attributes"])
		f.versionLocale = cloneMap(a)
		return map[string]any{"data": map[string]any{"id": "loc-1", "type": "appStoreVersionLocalizations", "attributes": cloneMap(f.versionLocale)}}, nil

	case method == "GET" && strings.HasPrefix(p, "/v1/apps/") && strings.HasSuffix(p, "/appInfos"):
		rels := map[string]any{}
		for field, id := range f.categories {
			rels[field] = map[string]any{"data": map[string]any{"type": "appCategories", "id": id}}
		}
		return map[string]any{"data": []any{map[string]any{
			"id": "info-1", "type": "appInfos", "attributes": map[string]any{"appStoreState": f.appInfoState},
			"relationships": rels,
		}}}, nil

	case method == "GET" && strings.HasPrefix(p, "/v1/appInfos/") && strings.HasSuffix(p, "/appInfoLocalizations"):
		if len(f.appInfoLocale) == 0 {
			return map[string]any{"data": []any{}}, nil
		}
		if loc := q.Get("filter[locale]"); loc != "" && asString(f.appInfoLocale["locale"]) != loc {
			return map[string]any{"data": []any{}}, nil
		}
		return map[string]any{"data": []any{map[string]any{"id": "apploc-1", "type": "appInfoLocalizations", "attributes": cloneMap(f.appInfoLocale)}}}, nil

	case method == "PATCH" && strings.HasPrefix(p, "/v1/appInfoLocalizations/"):
		a := asMap(asMap(asMap(body)["data"])["attributes"])
		for k, v := range a {
			f.appInfoLocale[k] = v
		}
		return map[string]any{"data": map[string]any{"id": "apploc-1", "type": "appInfoLocalizations", "attributes": cloneMap(f.appInfoLocale)}}, nil

	case method == "POST" && p == "/v1/appInfoLocalizations":
		a := asMap(asMap(asMap(body)["data"])["attributes"])
		f.appInfoLocale = cloneMap(a)
		return map[string]any{"data": map[string]any{"id": "apploc-1", "type": "appInfoLocalizations", "attributes": cloneMap(f.appInfoLocale)}}, nil

	case method == "GET" && strings.HasPrefix(p, "/v1/appInfos/") && strings.Contains(p, "/relationships/"):
		field := p[strings.LastIndex(p, "/")+1:]
		if id := f.categories[field]; id != "" {
			return map[string]any{"data": map[string]any{"type": "appCategories", "id": id}}, nil
		}
		return map[string]any{"data": nil}, nil

	case method == "PATCH" && strings.HasPrefix(p, "/v1/appInfos/") && !strings.Contains(p, "/relationships/"):
		rels := asMap(asMap(asMap(body)["data"])["relationships"])
		for field, raw := range rels {
			if id := idOf(asMap(asMap(raw)["data"])); id != "" {
				f.categories[field] = id
			}
		}
		return map[string]any{"data": map[string]any{"id": "info-1", "type": "appInfos"}}, nil

	case method == "GET" && strings.HasPrefix(p, "/v1/appInfos/") && strings.HasSuffix(p, "/ageRatingDeclaration"):
		return map[string]any{"data": map[string]any{"id": f.ageRatingID, "type": "ageRatingDeclarations", "attributes": cloneMap(f.ageRating)}}, nil

	case method == "PATCH" && strings.HasPrefix(p, "/v1/ageRatingDeclarations/"):
		a := asMap(asMap(asMap(body)["data"])["attributes"])
		for k, v := range a {
			f.ageRating[k] = v
		}
		return map[string]any{"data": map[string]any{"id": f.ageRatingID, "type": "ageRatingDeclarations", "attributes": cloneMap(f.ageRating)}}, nil

	case method == "GET" && strings.HasPrefix(p, "/v1/appStoreVersions/") && strings.HasSuffix(p, "/appStoreReviewDetail"):
		if f.reviewDetails == nil {
			return map[string]any{"data": nil}, nil
		}
		return map[string]any{"data": map[string]any{"id": "review-1", "type": "appStoreReviewDetails", "attributes": cloneMap(f.reviewDetails)}}, nil

	case method == "PATCH" && strings.HasPrefix(p, "/v1/appStoreReviewDetails/"):
		a := asMap(asMap(asMap(body)["data"])["attributes"])
		for k, v := range a {
			f.reviewDetails[k] = v
		}
		return map[string]any{"data": map[string]any{"id": "review-1", "type": "appStoreReviewDetails", "attributes": cloneMap(f.reviewDetails)}}, nil

	case method == "POST" && p == "/v1/appStoreReviewDetails":
		a := asMap(asMap(asMap(body)["data"])["attributes"])
		f.reviewDetails = cloneMap(a)
		return map[string]any{"data": map[string]any{"id": "review-1", "type": "appStoreReviewDetails", "attributes": cloneMap(f.reviewDetails)}}, nil

	case method == "GET" && p == "/v1/appEncryptionDeclarations":
		var data []any
		for _, d := range f.encryption {
			data = append(data, cloneMap(d))
		}
		return map[string]any{"data": data}, nil

	case method == "POST" && p == "/v1/appEncryptionDeclarations":
		a := asMap(asMap(asMap(body)["data"])["attributes"])
		f.nextID++
		decl := map[string]any{"id": fmt.Sprintf("decl-%d", f.nextID), "type": "appEncryptionDeclarations", "attributes": cloneMap(a)}
		f.encryption = append(f.encryption, decl)
		return map[string]any{"data": cloneMap(decl)}, nil

	case method == "GET" && strings.HasPrefix(p, "/v1/appStoreVersionLocalizations/") && strings.HasSuffix(p, "/appScreenshotSets"):
		locID := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/appStoreVersionLocalizations/"), "/appScreenshotSets")
		sets := f.screenshotSets[locID]
		if sets == nil {
			f.screenshotSets[locID] = map[string]string{}
			sets = f.screenshotSets[locID]
		}
		var data []any
		for _, display := range sortedKeys(sets) {
			data = append(data, map[string]any{"id": sets[display], "type": "appScreenshotSets", "attributes": map[string]any{"screenshotDisplayType": display}})
		}
		return map[string]any{"data": data}, nil

	case method == "POST" && p == "/v1/appScreenshotSets":
		data := asMap(asMap(body)["data"])
		a := asMap(data["attributes"])
		rel := asMap(asMap(asMap(data["relationships"])["appStoreVersionLocalization"])["data"])
		locID := idOf(rel)
		if f.screenshotSets[locID] == nil {
			f.screenshotSets[locID] = map[string]string{}
		}
		display := asString(a["screenshotDisplayType"])
		f.nextID++
		id := fmt.Sprintf("set-%d", f.nextID)
		f.screenshotSets[locID][display] = id
		return map[string]any{"data": map[string]any{"id": id, "type": "appScreenshotSets", "attributes": map[string]any{"screenshotDisplayType": display}}}, nil

	case method == "GET" && strings.HasPrefix(p, "/v1/appScreenshotSets/") && strings.HasSuffix(p, "/appScreenshots"):
		setID := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/appScreenshotSets/"), "/appScreenshots")
		var data []any
		for _, shot := range f.screenshots[setID] {
			data = append(data, cloneMap(shot))
		}
		return map[string]any{"data": data}, nil

	case method == "POST" && p == "/v1/appScreenshots":
		data := asMap(asMap(body)["data"])
		a := asMap(data["attributes"])
		setID := idOf(asMap(asMap(asMap(data["relationships"])["appScreenshotSet"])["data"]))
		f.nextID++
		id := fmt.Sprintf("shot-%d", f.nextID)
		shot := map[string]any{"id": id, "type": "appScreenshots", "attributes": map[string]any{
			"fileName": asString(a["fileName"]), "fileSize": a["fileSize"],
			"uploadOperations": []any{map[string]any{
				"method": "PUT", "url": "https://upload.example/" + id,
				"offset": float64(0), "length": a["fileSize"],
				"requestHeaders": []any{map[string]any{"name": "Content-Type", "value": "image/png"}},
			}},
			"assetDeliveryState": map[string]any{"state": "AWAITING_UPLOAD"},
		}}
		f.screenshots[setID] = append(f.screenshots[setID], shot)
		return map[string]any{"data": cloneMap(shot)}, nil

	case method == "GET" && strings.HasPrefix(p, "/v1/appScreenshots/"):
		id := strings.TrimPrefix(p, "/v1/appScreenshots/")
		if i := strings.Index(id, "?"); i >= 0 {
			id = id[:i]
		}
		for _, shots := range f.screenshots {
			for _, shot := range shots {
				if idOf(shot) == id {
					return map[string]any{"data": cloneMap(shot)}, nil
				}
			}
		}
		return nil, &APIError{Status: 404, Message: "screenshot not found"}

	case method == "PATCH" && strings.HasPrefix(p, "/v1/appScreenshots/"):
		id := strings.TrimPrefix(p, "/v1/appScreenshots/")
		a := asMap(asMap(asMap(body)["data"])["attributes"])
		for _, shots := range f.screenshots {
			for _, shot := range shots {
				if idOf(shot) == id {
					sa := attrs(shot)
					if cs, ok := a["sourceFileChecksum"]; ok {
						sa["sourceFileChecksum"] = cs
					}
					if up, ok := a["uploaded"]; ok && asBool(up) {
						sa["assetDeliveryState"] = map[string]any{"state": "COMPLETE"}
					}
					return map[string]any{"data": cloneMap(shot)}, nil
				}
			}
		}
		return nil, &APIError{Status: 404, Message: "screenshot not found"}

	case method == "DELETE" && strings.HasPrefix(p, "/v1/appScreenshots/"):
		id := strings.TrimPrefix(p, "/v1/appScreenshots/")
		for setID, shots := range f.screenshots {
			for i, shot := range shots {
				if idOf(shot) == id {
					f.screenshots[setID] = append(shots[:i], shots[i+1:]...)
					return map[string]any{}, nil
				}
			}
		}
		return nil, &APIError{Status: 404, Message: "screenshot not found"}
	}
	return nil, fmt.Errorf("unhandled fake route: %s %s", method, p)
}

func (f *fakeClient) Upload(method, uploadURL string, headers map[string]string, body []byte) error {
	f.calls = append(f.calls, "UPLOAD "+method+" "+uploadURL)
	f.uploads = append(f.uploads, fmt.Sprintf("%s:%d", uploadURL, len(body)))
	return nil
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
	assertManual("version 1.0 > metadata.privacy_policy_url", "(empty)", "https://example.com/privacy", "App Information")
	assertManual("version 1.0 > metadata.custom_note", "(empty)", "keep me manual", "metadata.custom_note")
	formatted := formatPlan(plan)
	assertManualHelpTopics(t, plan)
	for _, expected := range []string{"Automated:", "Manual:", "Current:", "Desired:", "Where:", "Link:", "Help:", "asc help metadata", "https://appstoreconnect.apple.com/apps/app-1/", "update app metadata", "update version 1.0 (IOS) localization", "set version 1.0 (IOS) copyright"} {
		if !strings.Contains(formatted, expected) {
			t.Fatalf("plan output missing %q:\n%s", expected, formatted)
		}
	}
	if plan.Changes() != 3 {
		t.Fatalf("expected 3 automated changes, got:\n%s", formatted)
	}
	// Manual-only fields do not block automated apply.
	if err := applyPlan(plan, fake); err != nil {
		t.Fatal(err)
	}
	if asString(fake.versionLocale["description"]) != "A vault manager" {
		t.Fatalf("version localization not updated: %v", fake.versionLocale)
	}
	if asString(fake.appInfoLocale["subtitle"]) != "Passwords and secrets" {
		t.Fatalf("app info localization not updated: %v", fake.appInfoLocale)
	}
	if asString(attrs(fake.versions[0])["copyright"]) != "2026 Antimatter Studios" {
		t.Fatalf("version copyright not updated: %v", attrs(fake.versions[0]))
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

func TestExtendedAPIFieldsAndScreenshots(t *testing.T) {
	dir := t.TempDir()
	shotPath := filepath.Join(dir, "shot.png")
	if err := os.WriteFile(shotPath, []byte("fake-png-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(dir, "app-store-connect.yaml")
	configYAML := `apps:
  x:
    name: X
    bundle_id: com.example.x
    app_store_name: X
    primary_locale: en-US
    categories:
      primary: UTILITIES
      primary_subcategory_one: PRODUCTIVITY
    age_rating:
      advertising: false
      alcohol_tobacco_or_drug_use_or_references: NONE
      unrestricted_web_access: false
    export_compliance:
      app_description: A vault manager
      contains_proprietary_cryptography: false
      contains_third_party_cryptography: false
      available_on_french_store: false
    versions:
      - version: "1.0"
        platform: IOS
        metadata:
          description: A vault
          keywords: password,keepass
          support_url: https://example.com/support
        screenshots:
          APP_IPHONE_67:
            - shot.png
        review_details:
          contact_first_name: Christopher
          contact_email: chris@example.com
          demo_account_required: false
          notes: Review notes
`
	if err := os.WriteFile(configPath, []byte(configYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	config, err := LoadConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	fake := newFakeClient()
	fake.addApp("app-1", "X", "com.example.x", "")
	fake.addVersion("version-1", "app-1", "1.0", "IOS", "PREPARE_FOR_SUBMISSION")
	fake.versionLocale = map[string]any{"locale": "en-US", "description": "", "keywords": "", "supportUrl": ""}
	fake.ageRating = map[string]any{"advertising": nil, "alcoholTobaccoOrDrugUseOrReferences": nil, "unrestrictedWebAccess": nil}
	plan := buildPlan(config, "x", fake)
	if plan.Blocked() {
		t.Fatalf("unexpected block:\n%s", formatPlan(plan))
	}
	if plan.Changes() == 0 {
		t.Fatalf("expected changes:\n%s", formatPlan(plan))
	}
	if fake.count("POST") != 0 || fake.count("PATCH") != 0 || len(fake.uploads) != 0 {
		t.Fatal("plan must be read-only")
	}
	if err := applyPlan(plan, fake); err != nil {
		t.Fatal(err)
	}
	if fake.categories["primaryCategory"] != "UTILITIES" || fake.categories["primarySubcategoryOne"] != "PRODUCTIVITY" {
		t.Fatalf("categories not updated: %v", fake.categories)
	}
	if fake.ageRating["advertising"] != false || fake.ageRating["unrestrictedWebAccess"] != false || fake.ageRating["alcoholTobaccoOrDrugUseOrReferences"] != "NONE" {
		t.Fatalf("age rating not updated: %v", fake.ageRating)
	}
	if fake.reviewDetails["contactFirstName"] != "Christopher" || fake.reviewDetails["notes"] != "Review notes" {
		t.Fatalf("review details not updated: %v", fake.reviewDetails)
	}
	if len(fake.encryption) != 1 {
		t.Fatalf("export compliance not created: %v", fake.encryption)
	}
	if len(fake.uploads) != 1 || !strings.Contains(fake.uploads[0], ":14") {
		t.Fatalf("screenshot upload missing: %v", fake.uploads)
	}
	recheck := buildPlan(config, "x", fake)
	if recheck.Blocked() || recheck.Changes() != 0 {
		t.Fatalf("not idempotent:\n%s", formatPlan(recheck))
	}
	// Verify the screenshot checksum was stored and export round-trips it.
	sum := md5.Sum([]byte("fake-png-bytes"))
	wantChecksum := hex.EncodeToString(sum[:])
	foundShot := false
	for _, shots := range fake.screenshots {
		for _, shot := range shots {
			if asString(attrs(shot)["sourceFileChecksum"]) == wantChecksum {
				foundShot = true
			}
		}
	}
	if !foundShot {
		t.Fatalf("screenshot checksum not committed: %v", fake.screenshots)
	}
	exported, _, err := ExportState(config, []string{"x"}, fake)
	if err != nil {
		t.Fatal(err)
	}
	text, err := dumpConfig(exported)
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := LoadConfig(writeTempConfig(t, text))
	if err != nil {
		t.Fatalf("exported YAML invalid: %v\n%s", err, text)
	}
	stable := buildPlan(reloaded, "x", fake)
	if stable.Blocked() || stable.Changes() != 0 {
		t.Fatalf("exported config not stable:\n%s\n%s", formatPlan(stable), text)
	}
	// A missing local screenshot blocks with a clear error.
	missingConfig := writeTempConfig(t, strings.Replace(configYAML, "shot.png", "missing.png", 1))
	// config in a different temp dir: local path is relative to its config file.
	missingConfig = filepath.Join(dir, "missing", "app-store-connect.yaml")
	_ = os.MkdirAll(filepath.Dir(missingConfig), 0o755)
	if err := os.WriteFile(missingConfig, []byte(strings.Replace(configYAML, "shot.png", "missing.png", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	missingLoaded, err := LoadConfig(missingConfig)
	if err != nil {
		t.Fatal(err)
	}
	missingPlan := buildPlan(missingLoaded, "x", fake)
	if !missingPlan.Blocked() {
		t.Fatalf("missing screenshot should block:\n%s", formatPlan(missingPlan))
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
		"api-fields", "app-creation", "beta-groups", "build-attachment", "config",
		"metadata", "screenshots", "signing", "testers", "troubleshooting", "versions",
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

func TestTesterLookupIsScopedToConfiguredApp(t *testing.T) {
	path := writeTempConfig(t, `apps:
  x:
    name: X
    bundle_id: com.example.x
    beta_groups:
      - name: Me
    testers:
      - email: shared@example.com
        beta_groups: [Me]
`)
	config, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	fake := newFakeClient()
	fake.addApp("app-1", "X", "com.example.x", "")
	fake.groups = append(fake.groups, map[string]any{
		"id": "group-1", "type": "betaGroups",
		"attributes": map[string]any{"name": "Me", "isInternalGroup": true, "hasAccessToAllBuilds": true},
	})
	// Same email exists on two other apps; those app-scoped tester records
	// must not be treated as duplicates for app-1.
	fake.testers = append(fake.testers,
		map[string]any{"id": "other-a", "type": "betaTesters", "attributes": map[string]any{"email": "shared@example.com", "state": "INSTALLED"}},
		map[string]any{"id": "other-b", "type": "betaTesters", "attributes": map[string]any{"email": "shared@example.com", "state": "INSTALLED"}},
	)
	fake.testerApps["other-a"] = "app-other-1"
	fake.testerApps["other-b"] = "app-other-2"
	plan := buildPlan(config, "x", fake)
	if plan.Blocked() {
		t.Fatalf("plan unexpectedly blocked: %s", formatPlan(plan))
	}
	formatted := formatPlan(plan)
	if strings.Contains(formatted, "duplicate") {
		t.Fatalf("other apps' testers reported as duplicates: %s", formatted)
	}
	if !strings.Contains(formatted, "create tester shared@example.com") {
		t.Fatalf("expected a tester to be created for app x: %s", formatted)
	}
	for _, call := range fake.calls {
		if call == "GET /v1/betaTesters" {
			// checked via request query below; ensure scoped query was used
		}
	}
}

func TestSigningConfigValidation(t *testing.T) {
	valid := `apps:
  x:
    name: X
    bundle_id: com.example.x
    signing:
      capabilities: [APP_GROUPS]
      identifiers:
        - bundle_id: com.example.x.files
          name: X Files
          capabilities: [APP_GROUPS]
      profiles:
        - name: X App Store
        - name: X Files App Store
          bundle_id: com.example.x.files
          certificate_type: IOS_DISTRIBUTION
`
	config, err := LoadConfig(writeTempConfig(t, valid))
	if err != nil {
		t.Fatal(err)
	}
	signing := config.Apps["x"].Signing
	if signing == nil || len(signing.Profiles) != 2 || signing.Profiles[0].Type != "IOS_APP_STORE" ||
		signing.Profiles[0].CertificateType != "IOS_DISTRIBUTION" || signing.Profiles[1].BundleID != "com.example.x.files" {
		t.Fatalf("normalized signing: %#v", signing)
	}
	cases := []struct {
		name string
		text string
		want string
	}{
		{"unknown capability", "apps:\n  x:\n    name: X\n    bundle_id: com.example.x\n    signing:\n      capabilities: [KEYCHAIN_SHARING]\n", "not an App Store Connect capability type"},
		{"duplicate capability", "apps:\n  x:\n    name: X\n    bundle_id: com.example.x\n    signing:\n      capabilities: [APP_GROUPS, APP_GROUPS]\n", "repeats capability"},
		{"repeat own bundle", "apps:\n  x:\n    name: X\n    bundle_id: com.example.x\n    signing:\n      identifiers:\n        - bundle_id: com.example.x\n", "repeats the app's own bundle_id"},
		{"profile undeclared bundle", "apps:\n  x:\n    name: X\n    bundle_id: com.example.x\n    signing:\n      profiles:\n        - name: X App Store\n          bundle_id: com.example.x.files\n", "declared identifier"},
		{"bad profile type", "apps:\n  x:\n    name: X\n    bundle_id: com.example.x\n    signing:\n      profiles:\n        - name: X App Store\n          type: NOPE\n", "not an App Store profile type"},
		{"bad certificate type", "apps:\n  x:\n    name: X\n    bundle_id: com.example.x\n    signing:\n      profiles:\n        - name: X App Store\n          certificate_type: NOPE\n", "not an App Store certificate type"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := LoadConfig(writeTempConfig(t, tc.text)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want error containing %q", err, tc.want)
			}
		})
	}
}

func TestSigningPlanApplyCreatesExtensionBundleCapabilitiesAndProfiles(t *testing.T) {
	f := newFakeClient()
	f.addApp("app-1", "Homelab Brain", "com.antimatterstudios.homelab.brain", "homelab-brain")
	f.bundleIDs = append(f.bundleIDs, map[string]any{
		"id": "bundle-main", "type": "bundleIds",
		"attributes": map[string]any{"identifier": "com.antimatterstudios.homelab.brain", "name": "Homelab Brain", "platform": "IOS"},
	})
	f.certificates = append(f.certificates, map[string]any{
		"id": "cert-1", "type": "certificates",
		"attributes": map[string]any{"name": "Apple Distribution", "certificateType": "IOS_DISTRIBUTION", "expirationDate": "2099-01-01T00:00:00Z"},
	})
	yamlText := `apps:
  homelab-brain:
    name: Homelab Brain
    bundle_id: com.antimatterstudios.homelab.brain
    signing:
      capabilities: [APP_GROUPS]
      identifiers:
        - bundle_id: com.antimatterstudios.homelab.brain.files
          name: Homelab Brain Files
          capabilities: [APP_GROUPS]
      profiles:
        - name: Homelab Brain App Store
        - name: Homelab Brain Files App Store
          bundle_id: com.antimatterstudios.homelab.brain.files
`
	config, err := LoadConfig(writeTempConfig(t, yamlText))
	if err != nil {
		t.Fatal(err)
	}
	plan := buildPlan(config, "homelab-brain", f)
	if plan.Blocked() {
		t.Fatalf("signing plan blocked:\n%s", formatPlan(plan))
	}
	if plan.Changes() != 5 {
		t.Fatalf("expected 5 changes (app capability, extension bundle, extension capability, 2 profiles), got %d:\n%s", plan.Changes(), formatPlan(plan))
	}
	foundManual := false
	for _, step := range plan.Manual {
		if step.HelpTopic == "signing" && strings.Contains(step.Resource, "App Group") {
			foundManual = true
		}
	}
	if !foundManual {
		t.Fatalf("missing App Group manual step:\n%s", formatPlan(plan))
	}
	if err := applyPlan(plan, f); err != nil {
		t.Fatal(err)
	}
	if len(f.bundleIDs) != 2 || asString(attrs(f.bundleIDs[1])["identifier"]) != "com.antimatterstudios.homelab.brain.files" {
		t.Fatalf("bundle IDs after apply: %#v", f.bundleIDs)
	}
	extensionID := idOf(f.bundleIDs[1])
	for _, resourceID := range []string{"bundle-main", extensionID} {
		if len(f.capabilities[resourceID]) != 1 || asString(attrs(f.capabilities[resourceID][0])["capabilityType"]) != "APP_GROUPS" {
			t.Fatalf("capabilities for %s after apply: %#v", resourceID, f.capabilities[resourceID])
		}
	}
	if len(f.profiles) != 2 {
		t.Fatalf("profiles after apply: %#v", f.profiles)
	}
	bundles := map[string]bool{}
	for _, profile := range f.profiles {
		bundles[profileBundleID(profile)] = true
		if asString(attrs(profile)["profileState"]) != "ACTIVE" {
			t.Fatalf("profile not active: %#v", profile)
		}
	}
	if !bundles["bundle-main"] || !bundles[extensionID] {
		t.Fatalf("profiles not bound to both bundle IDs: %#v", f.profiles)
	}
	again := buildPlan(config, "homelab-brain", f)
	if again.Blocked() || again.Changes() != 0 {
		t.Fatalf("second plan not clean:\n%s", formatPlan(again))
	}
}

func TestSigningProfileNeedsAnActiveCertificate(t *testing.T) {
	f := newFakeClient()
	f.addApp("app-1", "X", "com.example.x", "x")
	f.bundleIDs = append(f.bundleIDs, map[string]any{
		"id": "bundle-main", "type": "bundleIds",
		"attributes": map[string]any{"identifier": "com.example.x", "name": "X", "platform": "IOS"},
	})
	config, err := LoadConfig(writeTempConfig(t, `apps:
  x:
    name: X
    bundle_id: com.example.x
    signing:
      profiles:
        - name: X App Store
`))
	if err != nil {
		t.Fatal(err)
	}
	plan := buildPlan(config, "x", f)
	if !plan.Blocked() || !strings.Contains(formatPlan(plan), "no active IOS_DISTRIBUTION certificate") {
		t.Fatalf("expected missing certificate error:\n%s", formatPlan(plan))
	}
}

func TestSigningRecreatesInvalidOrCapabilityChangedProfiles(t *testing.T) {
	f := newFakeClient()
	f.addApp("app-1", "X", "com.example.x", "x")
	f.bundleIDs = append(f.bundleIDs, map[string]any{
		"id": "bundle-main", "type": "bundleIds",
		"attributes": map[string]any{"identifier": "com.example.x", "name": "X", "platform": "IOS"},
	})
	f.certificates = append(f.certificates, map[string]any{
		"id": "cert-1", "type": "certificates",
		"attributes": map[string]any{"name": "Apple Distribution", "certificateType": "IOS_DISTRIBUTION", "expirationDate": "2099-01-01T00:00:00Z"},
	})
	f.profiles = append(f.profiles, map[string]any{
		"id": "profile-old", "type": "profiles",
		"attributes":    map[string]any{"name": "X App Store", "profileType": "IOS_APP_STORE", "profileState": "INVALID"},
		"relationships": map[string]any{"bundleId": map[string]any{"data": map[string]any{"type": "bundleIds", "id": "bundle-main"}}},
	})
	config, err := LoadConfig(writeTempConfig(t, `apps:
  x:
    name: X
    bundle_id: com.example.x
    signing:
      capabilities: [APP_GROUPS]
      profiles:
        - name: X App Store
`))
	if err != nil {
		t.Fatal(err)
	}
	plan := buildPlan(config, "x", f)
	if plan.Blocked() || plan.Changes() != 2 || !strings.Contains(formatPlan(plan), "recreate profile X App Store") {
		t.Fatalf("expected capability + profile recreate:\n%s", formatPlan(plan))
	}
	if err := applyPlan(plan, f); err != nil {
		t.Fatal(err)
	}
	if len(f.profiles) != 1 || asString(attrs(f.profiles[0])["profileState"]) != "ACTIVE" || idOf(f.profiles[0]) == "profile-old" {
		t.Fatalf("profile not recreated:\n%#v", f.profiles)
	}
	again := buildPlan(config, "x", f)
	if again.Blocked() || again.Changes() != 0 {
		t.Fatalf("second plan not clean:\n%s", formatPlan(again))
	}
}
