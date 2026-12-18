package main

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

type ExportFile struct {
	Apps map[string]ExportApp `yaml:"apps"`
}

type ExportApp struct {
	Name             string                  `yaml:"name"`
	BundleID         string                  `yaml:"bundle_id"`
	AppStoreName     string                  `yaml:"app_store_name,omitempty"`
	SKU              string                  `yaml:"sku,omitempty"`
	PrimaryLocale    string                  `yaml:"primary_locale,omitempty"`
	Versions         []ExportVersion         `yaml:"versions,omitempty"`
	BetaGroups       []ExportGroup           `yaml:"beta_groups,omitempty"`
	Testers          []ExportTester          `yaml:"testers,omitempty"`
	Metadata         map[string]ScalarString `yaml:"metadata,omitempty"`
	Categories       *CategoriesConfig       `yaml:"categories,omitempty"`
	AgeRating        map[string]any          `yaml:"age_rating,omitempty"`
	ExportCompliance *ExportComplianceConfig `yaml:"export_compliance,omitempty"`
	Signing          *SigningConfig          `yaml:"signing,omitempty"`
}

type ExportVersion struct {
	Version             ScalarString                  `yaml:"version"`
	Platform            string                        `yaml:"platform,omitempty"`
	Locale              string                        `yaml:"locale,omitempty"`
	ReleaseType         string                        `yaml:"release_type,omitempty"`
	EarliestReleaseDate string                        `yaml:"earliest_release_date,omitempty"`
	AttachBuild         *AttachBuildConfig            `yaml:"attach_build,omitempty"`
	Metadata            map[string]ScalarString       `yaml:"metadata,omitempty"`
	Screenshots         map[string][]ScreenshotConfig `yaml:"screenshots,omitempty"`
	ReviewDetails       *ReviewDetailsConfig          `yaml:"review_details,omitempty"`
}

type ExportGroup struct {
	Name                 string `yaml:"name"`
	IsInternal           *bool  `yaml:"is_internal,omitempty"`
	HasAccessToAllBuilds *bool  `yaml:"has_access_to_all_builds,omitempty"`
}

type ExportTester struct {
	Email      string   `yaml:"email"`
	FirstName  string   `yaml:"first_name,omitempty"`
	LastName   string   `yaml:"last_name,omitempty"`
	BetaGroups []string `yaml:"beta_groups,omitempty"`
}

func copyBool(value bool) *bool {
	return &value
}

// ExportState reads current App Store Connect state for the selected configured
// apps and returns it in the same YAML schema as the config. Missing versions,
// groups or testers are omitted; missing apps are omitted with a warning.
func ExportState(config *Config, keys []string, c Client) (*ExportFile, []string, error) {
	result := &ExportFile{Apps: map[string]ExportApp{}}
	var warnings []string
	for _, key := range keys {
		app := config.Apps[key]
		apps, err := listApps(c, app.BundleID)
		if err != nil {
			return nil, warnings, err
		}
		if len(apps) == 0 {
			warnings = append(warnings, fmt.Sprintf("app %s (%s) is not in App Store Connect; omitted from export", key, app.BundleID))
			continue
		}
		if len(apps) > 1 {
			return nil, warnings, fmt.Errorf("more than one app has bundle id %q", app.BundleID)
		}
		application := apps[0]
		appID := idOf(application)
		appAttrs := attrs(application)
		exported := ExportApp{
			Name:          app.Name,
			BundleID:      asString(appAttrs["bundleId"]),
			AppStoreName:  asString(appAttrs["name"]),
			SKU:           asString(appAttrs["sku"]),
			PrimaryLocale: asString(appAttrs["primaryLocale"]),
		}
		if exported.BundleID == "" {
			exported.BundleID = app.BundleID
		}
		if exported.AppStoreName == "" {
			exported.AppStoreName = app.AppStoreName
		}
		if exported.SKU == "" {
			exported.SKU = app.SKU
		}
		if exported.PrimaryLocale == "" {
			exported.PrimaryLocale = app.PrimaryLocale
		}

		var appInfoCurrent MetadataCurrent
		if len(app.Metadata) > 0 || app.Categories != nil || len(app.AgeRating) > 0 {
			appInfoCurrent = readAppInfoMetadata(c, appID, app.PrimaryLocale)
		}
		if len(app.Metadata) > 0 {
			exported.Metadata = map[string]ScalarString{}
			for _, field := range sortedKeys(app.Metadata) {
				if _, ok := appMetadataKeys[field]; ok {
					exported.Metadata[field] = ScalarString(appInfoCurrent.AppInfoAttrs[field])
				}
			}
			if len(exported.Metadata) == 0 {
				exported.Metadata = nil
			}
		}
		if app.Categories != nil {
			cats, err := exportCategories(c, appInfoCurrent.AppInfoID, app.Categories)
			if err != nil {
				return nil, warnings, err
			}
			exported.Categories = cats
		}
		if len(app.AgeRating) > 0 {
			age, err := exportAgeRating(c, appInfoCurrent.AppInfoID, app.AgeRating)
			if err != nil {
				return nil, warnings, err
			}
			exported.AgeRating = age
		}
		if app.ExportCompliance != nil {
			compliance, err := exportExportCompliance(c, appID, app.ExportCompliance)
			if err != nil {
				return nil, warnings, err
			}
			exported.ExportCompliance = compliance
		}
		if app.Signing != nil {
			signing, err := exportSigning(c, app)
			if err != nil {
				return nil, warnings, err
			}
			exported.Signing = signing
		}

		var allBuilds []Build
		buildsLoaded := false
		for _, desired := range app.Versions {
			versionString := string(desired.Version)
			found, err := listVersions(c, appID, versionString, desired.Platform)
			if err != nil {
				return nil, warnings, err
			}
			if len(found) > 1 {
				return nil, warnings, fmt.Errorf("more than one App Store version %s exists", versionString)
			}
			if len(found) == 0 {
				continue
			}
			version := found[0]
			versionID := idOf(version)
			versionAttrs := attrs(version)
			ev := ExportVersion{
				Version:     ScalarString(asString(versionAttrs["versionString"])),
				Platform:    asString(versionAttrs["platform"]),
				Locale:      desired.Locale,
				ReleaseType: asString(versionAttrs["releaseType"]),
			}
			if ev.Version == "" {
				ev.Version = desired.Version
			}
			if ev.Platform == "" {
				ev.Platform = desired.Platform
			}
			if ev.ReleaseType == "" {
				ev.ReleaseType = desired.ReleaseType
			}
			attached, err := getAttachedBuild(c, versionID)
			if err != nil {
				return nil, warnings, err
			}
			if attached != nil {
				number := attached.Number
				marketing := attached.MarketingVersion
				if number == "" || marketing == "" {
					if !buildsLoaded {
						allBuilds, err = listBuilds(c, appID, "")
						if err != nil {
							return nil, warnings, err
						}
						buildsLoaded = true
					}
					for _, b := range allBuilds {
						if b.ID == attached.ID {
							if number == "" {
								number = b.Number
							}
							if marketing == "" {
								marketing = b.MarketingVersion
							}
							break
						}
					}
				}
				attach := &AttachBuildConfig{Strategy: "build_number", BuildNumber: ScalarString(number)}
				if marketing != "" {
					attach.MarketingVersion = ScalarString(marketing)
				}
				ev.AttachBuild = attach
			}
			current := readMetadata(c, appID, versionID, desired.Locale, versionAttrs)
			if len(desired.Metadata) > 0 {
				ev.Metadata = map[string]ScalarString{}
				for _, field := range sortedKeys(desired.Metadata) {
					value := ""
					switch field {
					case "copyright":
						value = current.Copyright
					default:
						if _, ok := versionMetadataKeys[field]; ok {
							value = current.VersionAttrs[field]
						} else if _, ok := appMetadataKeys[field]; ok {
							value = appInfoCurrent.AppInfoAttrs[field]
						}
					}
					ev.Metadata[field] = ScalarString(value)
				}
			}
			if desired.EarliestReleaseDate != "" {
				ev.EarliestReleaseDate = asString(versionAttrs["earliestReleaseDate"])
			}
			if len(desired.Screenshots) > 0 {
				shots, err := exportScreenshots(c, versionID, desired.Locale, desired.Screenshots)
				if err != nil {
					return nil, warnings, err
				}
				ev.Screenshots = shots
			}
			if desired.ReviewDetails != nil {
				rd, err := exportReviewDetails(c, versionID, desired.ReviewDetails)
				if err != nil {
					return nil, warnings, err
				}
				ev.ReviewDetails = rd
			}
			exported.Versions = append(exported.Versions, ev)
		}

		exportedGroups := map[string]string{}
		groupIDs := map[string]string{}
		for _, desired := range app.BetaGroups {
			allGroups, err := listBetaGroups(c, appID)
			if err != nil {
				return nil, warnings, err
			}
			var found map[string]any
			for _, group := range allGroups {
				if asString(attrs(group)["name"]) == desired.Name {
					found = group
					break
				}
			}
			if found == nil {
				continue
			}
			a := attrs(found)
			exported.BetaGroups = append(exported.BetaGroups, ExportGroup{
				Name:                 asString(a["name"]),
				IsInternal:           copyBool(asBool(a["isInternalGroup"])),
				HasAccessToAllBuilds: copyBool(asBool(a["hasAccessToAllBuilds"])),
			})
			exportedGroups[desired.Name] = asString(a["name"])
			groupIDs[desired.Name] = idOf(found)
		}

		declaredGroups := make([]string, 0, len(app.BetaGroups))
		for _, group := range app.BetaGroups {
			declaredGroups = append(declaredGroups, group.Name)
		}
		memberships := map[string]map[string]bool{}
		for name, groupID := range groupIDs {
			set := map[string]bool{}
			list, err := listGroupTesters(c, groupID)
			if err != nil {
				return nil, warnings, err
			}
			for _, tester := range list {
				set[strings.ToLower(asString(attrs(tester)["email"]))] = true
			}
			memberships[name] = set
		}

		for _, desired := range app.Testers {
			matches, err := findTestersByEmail(c, appID, desired.Email)
			if err != nil {
				return nil, warnings, err
			}
			if len(matches) == 0 {
				continue
			}
			if len(matches) > 1 {
				warnings = append(warnings, fmt.Sprintf("tester %s has %d duplicate App Store Connect records; exporting one", desired.Email, len(matches)))
			}
			a := attrs(matches[0])
			et := ExportTester{
				Email:     asString(a["email"]),
				FirstName: asString(a["firstName"]),
				LastName:  asString(a["lastName"]),
			}
			if et.Email == "" {
				et.Email = desired.Email
			}
			lower := strings.ToLower(et.Email)
			for _, name := range declaredGroups {
				if memberships[name][lower] {
					et.BetaGroups = append(et.BetaGroups, name)
				}
			}
			exported.Testers = append(exported.Testers, et)
		}
		result.Apps[key] = exported
	}
	return result, warnings, nil
}

func dumpConfig(file *ExportFile) (string, error) {
	encoded, err := yaml.Marshal(file)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}
