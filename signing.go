package main

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var bundleIdentifierPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]*[A-Za-z0-9]$`)

// The App Store Connect API's capability types. Keychain Sharing is an
// entitlement, not a capability there; App Group containers are also not in the
// API (see the signing manual).
var knownCapabilityTypes = map[string]bool{
	"ICLOUD": true, "IN_APP_PURCHASE": true, "GAME_CENTER": true, "PUSH_NOTIFICATIONS": true,
	"WALLET": true, "INTER_APP_AUDIO": true, "MAPS": true, "ASSOCIATED_DOMAINS": true,
	"PERSONAL_VPN": true, "APP_GROUPS": true, "HEALTHKIT": true, "HOMEKIT": true,
	"WIRELESS_ACCESSORY_CONFIGURATION": true, "APPLE_PAY": true, "DATA_PROTECTION": true,
	"SIRIKIT": true, "NETWORK_EXTENSIONS": true, "MULTIPATH": true, "HOT_SPOT": true,
	"NFC_TAG_READING": true, "CLASSKIT": true, "AUTOFILL_CREDENTIAL_PROVIDER": true,
	"ACCESS_WIFI_INFORMATION": true, "NETWORK_CUSTOM_PROTOCOL": true,
	"COREMEDIA_HLS_LOW_LATENCY": true, "SYSTEM_EXTENSION_INSTALL": true,
	"USER_MANAGEMENT": true, "APPLE_ID_AUTH": true,
}

var knownProfileTypes = map[string]bool{
	"IOS_APP_DEVELOPMENT": true, "IOS_APP_STORE": true, "IOS_APP_ADHOC": true, "IOS_APP_INHOUSE": true,
	"MAC_APP_DEVELOPMENT": true, "MAC_APP_STORE": true, "MAC_APP_DIRECT": true,
	"TVOS_APP_DEVELOPMENT": true, "TVOS_APP_STORE": true, "TVOS_APP_ADHOC": true, "TVOS_APP_INHOUSE": true,
	"MAC_CATALYST_APP_DEVELOPMENT": true, "MAC_CATALYST_APP_STORE": true, "MAC_CATALYST_APP_DIRECT": true,
}

var knownCertificateTypes = map[string]bool{
	"APPLE_PAY": true, "APPLE_PAY_MERCHANT_IDENTITY": true, "APPLE_PAY_PSP_IDENTITY": true,
	"APPLE_PAY_RSA": true, "DEVELOPER_ID_KEXT": true, "DEVELOPER_ID_KEXT_G2": true,
	"DEVELOPER_ID_APPLICATION": true, "DEVELOPER_ID_APPLICATION_G2": true,
	"DEVELOPMENT": true, "DISTRIBUTION": true, "IDENTITY_ACCESS": true,
	"IOS_DEVELOPMENT": true, "IOS_DISTRIBUTION": true, "MAC_APP_DISTRIBUTION": true,
	"MAC_INSTALLER_DISTRIBUTION": true, "MAC_APP_DEVELOPMENT": true,
	"PASS_TYPE_ID": true, "PASS_TYPE_ID_WITH_NFC": true,
}

func normalizeCapabilities(list []string, where string) ([]string, error) {
	seen := map[string]bool{}
	out := make([]string, 0, len(list))
	for i, raw := range list {
		name := strings.TrimSpace(raw)
		if !knownCapabilityTypes[name] {
			return nil, fmt.Errorf("%s[%d] %q is not an App Store Connect capability type", where, i, raw)
		}
		if seen[name] {
			return nil, fmt.Errorf("%s repeats capability %q", where, name)
		}
		seen[name] = true
		out = append(out, name)
	}
	return out, nil
}

func normalizeSigning(app *AppConfig, where string) error {
	signing := app.Signing
	caps, err := normalizeCapabilities(signing.Capabilities, where+".signing.capabilities")
	if err != nil {
		return err
	}
	signing.Capabilities = caps
	seenIDs := map[string]bool{}
	for i := range signing.Identifiers {
		identifier := &signing.Identifiers[i]
		iw := fmt.Sprintf("%s.signing.identifiers[%d]", where, i)
		identifier.BundleID = strings.TrimSpace(identifier.BundleID)
		if identifier.BundleID == "" || !bundleIdentifierPattern.MatchString(identifier.BundleID) {
			return fmt.Errorf("%s.bundle_id must be a bundle identifier", iw)
		}
		if identifier.BundleID == app.BundleID {
			return fmt.Errorf("%s.bundle_id repeats the app's own bundle_id", iw)
		}
		if seenIDs[identifier.BundleID] {
			return fmt.Errorf("%s.bundle_id repeats %q", iw, identifier.BundleID)
		}
		seenIDs[identifier.BundleID] = true
		identifier.Name = strings.TrimSpace(identifier.Name)
		if identifier.Name == "" {
			identifier.Name = identifier.BundleID
		}
		caps, err := normalizeCapabilities(identifier.Capabilities, iw+".capabilities")
		if err != nil {
			return err
		}
		identifier.Capabilities = caps
	}
	seenProfiles := map[string]bool{}
	for i := range signing.Profiles {
		profile := &signing.Profiles[i]
		pw := fmt.Sprintf("%s.signing.profiles[%d]", where, i)
		profile.Name = strings.TrimSpace(profile.Name)
		if profile.Name == "" {
			return fmt.Errorf("%s.name is required", pw)
		}
		if seenProfiles[profile.Name] {
			return fmt.Errorf("%s.name repeats %q", pw, profile.Name)
		}
		seenProfiles[profile.Name] = true
		profile.Type = strings.TrimSpace(profile.Type)
		if profile.Type == "" {
			profile.Type = "IOS_APP_STORE"
		}
		if !knownProfileTypes[profile.Type] {
			return fmt.Errorf("%s.type %q is not an App Store profile type", pw, profile.Type)
		}
		profile.BundleID = strings.TrimSpace(profile.BundleID)
		if profile.BundleID == "" {
			profile.BundleID = app.BundleID
		}
		if profile.BundleID != app.BundleID && !seenIDs[profile.BundleID] {
			return fmt.Errorf("%s.bundle_id must be the app's bundle_id or a declared identifier", pw)
		}
		profile.CertificateType = strings.TrimSpace(profile.CertificateType)
		if profile.CertificateType == "" {
			profile.CertificateType = "IOS_DISTRIBUTION"
		}
		if !knownCertificateTypes[profile.CertificateType] {
			return fmt.Errorf("%s.certificate_type %q is not an App Store certificate type", pw, profile.CertificateType)
		}
	}
	return nil
}

func listBundleIDs(c Client, identifier string) ([]map[string]any, error) {
	params := url.Values{}
	params.Set("filter[identifier]", identifier)
	params.Set("fields[bundleIds]", "identifier,name,platform,seedId")
	params.Set("limit", "10")
	resp, err := c.Do("GET", query("v1/bundleIds", params), nil)
	if err != nil {
		return nil, err
	}
	// App Store Connect's identifier filter also returns an extension whose
	// identifier starts with the app's; keep only the exact identifier.
	var exact []map[string]any
	for _, item := range items(resp) {
		if asString(attrs(item)["identifier"]) == identifier {
			exact = append(exact, item)
		}
	}
	return exact, nil
}

func findBundleID(c Client, identifier string) (string, error) {
	found, err := listBundleIDs(c, identifier)
	if err != nil {
		return "", err
	}
	if len(found) > 1 {
		return "", fmt.Errorf("more than one bundle ID is %q", identifier)
	}
	if len(found) == 0 {
		return "", nil
	}
	return idOf(found[0]), nil
}

func listCapabilities(c Client, bundleResourceID string) ([]map[string]any, error) {
	params := url.Values{}
	params.Set("fields[bundleIdCapabilities]", "capabilityType,settings")
	// The bundleIdCapabilities relationship rejects limit (PARAMETER_ERROR.ILLEGAL).
	resp, err := c.Do("GET", query(fmt.Sprintf("v1/bundleIds/%s/bundleIdCapabilities", bundleResourceID), params), nil)
	if err != nil {
		return nil, err
	}
	return items(resp), nil
}

func capabilityBody(bundleResourceID, capability string) map[string]any {
	return map[string]any{"data": map[string]any{
		"type":       "bundleIdCapabilities",
		"attributes": map[string]any{"capabilityType": capability},
		"relationships": map[string]any{"bundleId": map[string]any{
			"data": map[string]any{"type": "bundleIds", "id": bundleResourceID},
		}},
	}}
}

func enableCapabilityAction(c Client, bundleIdentifier, bundleResourceID, capability string) *Action {
	return &Action{
		Kind:        "signing-enable-capability",
		Description: fmt.Sprintf("enable capability %s on bundle ID %s", capability, bundleIdentifier),
		Run: func(client Client, ctx *PlanContext) error {
			id := bundleResourceID
			if id == "" {
				var err error
				id, err = findBundleID(client, bundleIdentifier)
				if err != nil {
					return err
				}
				if id == "" {
					return fmt.Errorf("bundle ID %s was not created", bundleIdentifier)
				}
			}
			_, err := client.Do("POST", "v1/bundleIdCapabilities", capabilityBody(id, capability))
			return err
		},
	}
}

func planCapability(plan *Plan, c Client, bundleIdentifier string, bundleResourceID string, capability string, changed map[string]bool) {
	if bundleResourceID == "" {
		if changed != nil {
			changed[bundleIdentifier] = true
		}
		plan.Entries = append(plan.Entries, Entry{
			Status: "plan",
			Text:   fmt.Sprintf("enable capability %s on bundle ID %s", capability, bundleIdentifier),
			Action: enableCapabilityAction(c, bundleIdentifier, "", capability),
		})
		return
	}
	existing, err := listCapabilities(c, bundleResourceID)
	if err != nil {
		plan.Entries = append(plan.Entries, Entry{Status: "error", Text: err.Error()})
		return
	}
	for _, item := range existing {
		if asString(attrs(item)["capabilityType"]) == capability {
			plan.Entries = append(plan.Entries, Entry{
				Status: "ok",
				Text:   fmt.Sprintf("capability %s is enabled on bundle ID %s", capability, bundleIdentifier),
			})
			return
		}
	}
	if changed != nil {
		changed[bundleIdentifier] = true
	}
	plan.Entries = append(plan.Entries, Entry{
		Status: "plan",
		Text:   fmt.Sprintf("enable capability %s on bundle ID %s", capability, bundleIdentifier),
		Action: enableCapabilityAction(c, bundleIdentifier, bundleResourceID, capability),
	})
}

func planIdentifier(plan *Plan, app AppConfig, c Client, identifier IdentifierConfig, changed map[string]bool) {
	found, err := listBundleIDs(c, identifier.BundleID)
	if err != nil {
		plan.Entries = append(plan.Entries, Entry{Status: "error", Text: err.Error()})
		return
	}
	if len(found) > 1 {
		plan.Entries = append(plan.Entries, Entry{Status: "error", Text: fmt.Sprintf("more than one bundle ID is %q", identifier.BundleID)})
		return
	}
	resourceID := ""
	if len(found) == 1 {
		resourceID = idOf(found[0])
		plan.Entries = append(plan.Entries, Entry{Status: "ok", Text: fmt.Sprintf("bundle ID %s exists", identifier.BundleID)})
	} else {
		name := identifier.Name
		body := map[string]any{"data": map[string]any{
			"type": "bundleIds",
			"attributes": map[string]any{
				"identifier": identifier.BundleID, "name": name, "platform": "IOS",
			},
		}}
		action := &Action{
			Kind:        "signing-create-bundle-id",
			Description: fmt.Sprintf("create bundle ID %s", identifier.BundleID),
			Run: func(client Client, ctx *PlanContext) error {
				resp, err := client.Do("POST", "v1/bundleIds", body)
				if err != nil {
					return err
				}
				if item, ok := dataObject(resp); ok && ctx != nil && ctx.BundleIDs != nil {
					ctx.BundleIDs[identifier.BundleID] = idOf(item)
				}
				return nil
			},
		}
		plan.Entries = append(plan.Entries, Entry{
			Status: "plan", Text: fmt.Sprintf("create bundle ID %s (%s)", identifier.BundleID, name), Action: action,
		})
	}
	for _, capability := range identifier.Capabilities {
		planCapability(plan, c, identifier.BundleID, resourceID, capability, changed)
	}
}

func listProfilesByName(c Client, name string) ([]map[string]any, error) {
	params := url.Values{}
	params.Set("filter[name]", name)
	params.Set("fields[profiles]", "name,profileState,profileType,bundleId")
	params.Set("limit", "200")
	resp, err := c.Do("GET", query("v1/profiles", params), nil)
	if err != nil {
		return nil, err
	}
	return items(resp), nil
}

func profileBundleID(item map[string]any) string {
	relationships := asMap(item["relationships"])
	data := asMap(asMap(relationships["bundleId"])["data"])
	return asString(data["id"])
}

func findCertificate(c Client, certificateType string) (string, error) {
	types := []string{certificateType}
	if certificateType == "IOS_DISTRIBUTION" {
		types = append(types, "DISTRIBUTION")
	}
	for _, kind := range types {
		params := url.Values{}
		params.Set("filter[certificateType]", kind)
		params.Set("fields[certificates]", "name,certificateType,expirationDate")
		params.Set("limit", "200")
		resp, err := c.Do("GET", query("v1/certificates", params), nil)
		if err != nil {
			return "", err
		}
		var best map[string]any
		var bestExpiry time.Time
		for _, item := range items(resp) {
			expiryText := asString(attrs(item)["expirationDate"])
			expiry, parseErr := time.Parse(time.RFC3339, expiryText)
			if parseErr == nil && !expiry.After(time.Now()) {
				continue
			}
			if best == nil || (parseErr == nil && expiry.After(bestExpiry)) {
				best = item
				bestExpiry = expiry
			}
		}
		if best != nil {
			return idOf(best), nil
		}
	}
	return "", nil
}

func createProfile(client Client, ctx *PlanContext, profile ProfileConfig, certificateID string) error {
	bundleID := ""
	if ctx != nil && ctx.BundleIDs != nil {
		bundleID = ctx.BundleIDs[profile.BundleID]
	}
	if bundleID == "" {
		var err error
		bundleID, err = findBundleID(client, profile.BundleID)
		if err != nil {
			return err
		}
	}
	if bundleID == "" {
		return fmt.Errorf("bundle ID %s was not created", profile.BundleID)
	}
	body := map[string]any{"data": map[string]any{
		"type": "profiles",
		"attributes": map[string]any{
			"name": profile.Name, "profileType": profile.Type,
		},
		"relationships": map[string]any{
			"bundleId": map[string]any{"data": map[string]any{"type": "bundleIds", "id": bundleID}},
			"certificates": map[string]any{"data": []any{
				map[string]any{"type": "certificates", "id": certificateID},
			}},
		},
	}}
	_, err := client.Do("POST", "v1/profiles", body)
	return err
}

func createProfileAction(c Client, app AppConfig, profile ProfileConfig, certificateID string) *Action {
	return &Action{
		Kind:        "signing-create-profile",
		Description: fmt.Sprintf("create profile %s (%s) for %s", profile.Name, profile.Type, profile.BundleID),
		Run: func(client Client, ctx *PlanContext) error {
			return createProfile(client, ctx, profile, certificateID)
		},
	}
}

func recreateProfileAction(c Client, app AppConfig, profile ProfileConfig, certificateID, profileID string) *Action {
	return &Action{
		Kind:        "signing-recreate-profile",
		Description: fmt.Sprintf("recreate profile %s (%s) for %s", profile.Name, profile.Type, profile.BundleID),
		Run: func(client Client, ctx *PlanContext) error {
			if profileID != "" {
				if _, err := client.Do("DELETE", "v1/profiles/"+profileID, nil); err != nil && !isNotFound(err) {
					return err
				}
			}
			return createProfile(client, ctx, profile, certificateID)
		},
	}
}

func planProfile(plan *Plan, app AppConfig, c Client, profile ProfileConfig, capabilityChanged bool) {
	certificateID, err := findCertificate(c, profile.CertificateType)
	if err != nil {
		plan.Entries = append(plan.Entries, Entry{Status: "error", Text: err.Error()})
		return
	}
	if certificateID == "" {
		plan.Entries = append(plan.Entries, Entry{
			Status: "error",
			Text:   fmt.Sprintf("no active %s certificate is in App Store Connect; create or upload one before profile %s", profile.CertificateType, profile.Name),
		})
		return
	}
	bundleResourceID, err := findBundleID(c, profile.BundleID)
	if err != nil {
		plan.Entries = append(plan.Entries, Entry{Status: "error", Text: err.Error()})
		return
	}
	existing, err := listProfilesByName(c, profile.Name)
	if err != nil {
		plan.Entries = append(plan.Entries, Entry{Status: "error", Text: err.Error()})
		return
	}
	for _, item := range existing {
		if asString(attrs(item)["name"]) != profile.Name {
			continue
		}
		if bundleResourceID != "" && profileBundleID(item) != "" && profileBundleID(item) != bundleResourceID {
			plan.Entries = append(plan.Entries, Entry{
				Status: "error",
				Text:   fmt.Sprintf("profile name %q is already used for another bundle ID", profile.Name),
			})
			return
		}
		state := asString(attrs(item)["profileState"])
		if state == "ACTIVE" && !capabilityChanged {
			plan.Entries = append(plan.Entries, Entry{Status: "ok", Text: fmt.Sprintf("profile %s exists (active)", profile.Name)})
			return
		}
		// Enabling a capability invalidates an active profile; App Store Connect
		// has no profile update, so delete the inactive (or soon invalid) one
		// and create it again with the new entitlements.
		reason := ""
		if state != "ACTIVE" {
			reason = fmt.Sprintf(" (current %s)", state)
		} else if capabilityChanged {
			reason = " (capability changed)"
		}
		plan.Entries = append(plan.Entries, Entry{
			Status: "plan",
			Text:   fmt.Sprintf("recreate profile %s (%s) for %s%s", profile.Name, profile.Type, profile.BundleID, reason),
			Action: recreateProfileAction(c, app, profile, certificateID, idOf(item)),
		})
		return
	}
	plan.Entries = append(plan.Entries, Entry{
		Status: "plan",
		Text:   fmt.Sprintf("create profile %s (%s) for %s", profile.Name, profile.Type, profile.BundleID),
		Action: createProfileAction(c, app, profile, certificateID),
	})
}

func planSigning(plan *Plan, app AppConfig, c Client) {
	if app.Signing == nil {
		return
	}
	signing := app.Signing
	changed := map[string]bool{}
	appResourceID, err := findBundleID(c, app.BundleID)
	if err != nil {
		plan.Entries = append(plan.Entries, Entry{Status: "error", Text: err.Error()})
		return
	}
	if appResourceID == "" {
		plan.Entries = append(plan.Entries, Entry{Status: "error", Text: fmt.Sprintf("bundle ID %s is missing from App Store Connect", app.BundleID)})
	} else if len(signing.Capabilities) > 0 {
		plan.Entries = append(plan.Entries, Entry{Status: "ok", Text: fmt.Sprintf("bundle ID %s exists", app.BundleID)})
		for _, capability := range signing.Capabilities {
			planCapability(plan, c, app.BundleID, appResourceID, capability, changed)
		}
	}
	for _, identifier := range signing.Identifiers {
		planIdentifier(plan, app, c, identifier, changed)
	}
	for _, profile := range signing.Profiles {
		planProfile(plan, app, c, profile, changed[profile.BundleID])
	}
	hasAppGroups := false
	for _, capability := range signing.Capabilities {
		hasAppGroups = hasAppGroups || capability == "APP_GROUPS"
	}
	for _, identifier := range signing.Identifiers {
		for _, capability := range identifier.Capabilities {
			hasAppGroups = hasAppGroups || capability == "APP_GROUPS"
		}
	}
	if hasAppGroups {
		plan.AddManual(
			"signing > App Group containers",
			"(not available in the App Store Connect API)",
			"Associate the App Group identifier with each bundle ID, then recreate the profiles so they contain com.apple.security.application-groups",
			"Certificates, IDs & Profiles > Identifiers > Bundle ID > App Groups, or fastlane produce group / associate_group",
			"https://developer.apple.com/account/resources/identifiers/list",
			"signing",
		)
	}
}

// exportSigning keeps the configured signing entries that the live App Store
// Connect state currently has, in the same order as the config.
func exportSigning(c Client, app AppConfig) (*SigningConfig, error) {
	d := app.Signing
	if d == nil {
		return nil, nil
	}
	out := &SigningConfig{}
	enabled := func(bundleResourceID string, wanted []string) ([]string, error) {
		if bundleResourceID == "" || len(wanted) == 0 {
			return nil, nil
		}
		live, err := listCapabilities(c, bundleResourceID)
		if err != nil {
			return nil, err
		}
		have := map[string]bool{}
		for _, item := range live {
			have[asString(attrs(item)["capabilityType"])] = true
		}
		var result []string
		for _, capability := range wanted {
			if have[capability] {
				result = append(result, capability)
			}
		}
		return result, nil
	}
	mainID, err := findBundleID(c, app.BundleID)
	if err != nil {
		return nil, err
	}
	if out.Capabilities, err = enabled(mainID, d.Capabilities); err != nil {
		return nil, err
	}
	for _, identifier := range d.Identifiers {
		found, err := listBundleIDs(c, identifier.BundleID)
		if err != nil {
			return nil, err
		}
		if len(found) != 1 {
			continue
		}
		item := IdentifierConfig{BundleID: identifier.BundleID, Name: asString(attrs(found[0])["name"])}
		if item.Name == "" {
			item.Name = identifier.Name
		}
		if item.Capabilities, err = enabled(idOf(found[0]), identifier.Capabilities); err != nil {
			return nil, err
		}
		out.Identifiers = append(out.Identifiers, item)
	}
	for _, profile := range d.Profiles {
		found, err := listProfilesByName(c, profile.Name)
		if err != nil {
			return nil, err
		}
		for _, item := range found {
			if asString(attrs(item)["name"]) == profile.Name && asString(attrs(item)["profileState"]) == "ACTIVE" {
				out.Profiles = append(out.Profiles, profile)
				break
			}
		}
	}
	if len(out.Capabilities) == 0 && len(out.Identifiers) == 0 && len(out.Profiles) == 0 {
		return nil, nil
	}
	return out, nil
}
