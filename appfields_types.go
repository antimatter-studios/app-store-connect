package main

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

type CategoriesConfig struct {
	Primary                 string `yaml:"primary,omitempty"`
	PrimarySubcategoryOne   string `yaml:"primary_subcategory_one,omitempty"`
	PrimarySubcategoryTwo   string `yaml:"primary_subcategory_two,omitempty"`
	Secondary               string `yaml:"secondary,omitempty"`
	SecondarySubcategoryOne string `yaml:"secondary_subcategory_one,omitempty"`
	SecondarySubcategoryTwo string `yaml:"secondary_subcategory_two,omitempty"`
}

type ExportComplianceConfig struct {
	AppDescription                  string `yaml:"app_description,omitempty"`
	ContainsProprietaryCryptography bool   `yaml:"contains_proprietary_cryptography,omitempty"`
	ContainsThirdPartyCryptography  bool   `yaml:"contains_third_party_cryptography,omitempty"`
	AvailableOnFrenchStore          bool   `yaml:"available_on_french_store,omitempty"`
}

type ReviewDetailsConfig struct {
	ContactFirstName    string `yaml:"contact_first_name,omitempty"`
	ContactLastName     string `yaml:"contact_last_name,omitempty"`
	ContactPhone        string `yaml:"contact_phone,omitempty"`
	ContactEmail        string `yaml:"contact_email,omitempty"`
	DemoAccountRequired *bool  `yaml:"demo_account_required,omitempty"`
	DemoAccountName     string `yaml:"demo_account_name,omitempty"`
	DemoAccountPassword string `yaml:"demo_account_password,omitempty"`
	Notes               string `yaml:"notes,omitempty"`
}

// ScreenshotConfig is either a local path (relative to the config file) or an
// exported remote reference (file_name + source_file_checksum). Remote entries
// let `asc export` round-trip through `asc plan` without local image files.
type ScreenshotConfig struct {
	Path     string `yaml:"path,omitempty"`
	FileName string `yaml:"file_name,omitempty"`
	Checksum string `yaml:"source_file_checksum,omitempty"`
}

func (s *ScreenshotConfig) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		if node.Tag != "!!str" {
			return fmt.Errorf("screenshot entry must be a path string or a mapping")
		}
		s.Path = node.Value
		return nil
	}
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("screenshot entry must be a path string or a mapping")
	}
	seen := map[string]bool{}
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i].Value
		value := node.Content[i+1]
		if seen[key] {
			return fmt.Errorf("duplicate screenshot key %q", key)
		}
		seen[key] = true
		if value.Kind != yaml.ScalarNode || value.Tag != "!!str" {
			return fmt.Errorf("screenshot.%s must be a string", key)
		}
		switch key {
		case "path":
			s.Path = value.Value
		case "file_name":
			s.FileName = value.Value
		case "source_file_checksum":
			s.Checksum = value.Value
		default:
			return fmt.Errorf("unknown screenshot field %q", key)
		}
	}
	if s.Path == "" && s.FileName == "" {
		return fmt.Errorf("screenshot entry needs path or file_name")
	}
	if s.Path != "" && s.FileName != "" {
		return fmt.Errorf("screenshot entry cannot set both path and file_name")
	}
	return nil
}

func (s ScreenshotConfig) MarshalYAML() (any, error) {
	if s.FileName != "" || s.Checksum != "" {
		out := map[string]string{"file_name": s.FileName}
		if s.Checksum != "" {
			out["source_file_checksum"] = s.Checksum
		}
		return out, nil
	}
	return s.Path, nil
}

var screenshotDisplayTypes = map[string]bool{
	"APP_IPHONE_67": true, "APP_IPHONE_61": true, "APP_IPHONE_65": true,
	"APP_IPHONE_58": true, "APP_IPHONE_55": true, "APP_IPHONE_47": true,
	"APP_IPHONE_40": true, "APP_IPHONE_35": true,
	"APP_IPAD_PRO_3GEN_129": true, "APP_IPAD_PRO_3GEN_11": true,
	"APP_IPAD_PRO_129": true, "APP_IPAD_105": true, "APP_IPAD_97": true,
	"APP_DESKTOP": true, "APP_WATCH_ULTRA": true, "APP_WATCH_SERIES_10": true,
	"APP_WATCH_SERIES_7": true, "APP_WATCH_SERIES_4": true,
	"APP_WATCH_SERIES_3": true, "APP_APPLE_TV": true, "APP_APPLE_VISION_PRO": true,
	"IMESSAGE_APP_IPHONE_67": true, "IMESSAGE_APP_IPHONE_61": true,
	"IMESSAGE_APP_IPHONE_65": true, "IMESSAGE_APP_IPHONE_58": true,
	"IMESSAGE_APP_IPHONE_55": true, "IMESSAGE_APP_IPHONE_47": true,
	"IMESSAGE_APP_IPHONE_40": true, "IMESSAGE_APP_IPAD_PRO_3GEN_129": true,
	"IMESSAGE_APP_IPAD_PRO_3GEN_11": true, "IMESSAGE_APP_IPAD_PRO_129": true,
	"IMESSAGE_APP_IPAD_105": true, "IMESSAGE_APP_IPAD_97": true,
}

var knownAppCategories = map[string]bool{
	"STICKERS_EMOJI_AND_EXPRESSIONS": true, "GAMES_ACTION": true, "BUSINESS": true,
	"SOCIAL_NETWORKING": true, "GAMES_STRATEGY": true, "GAMES_SPORTS": true,
	"STICKERS_CELEBRATIONS": true, "STICKERS": true, "GAMES": true,
	"GAMES_CASUAL": true, "STICKERS_SPORTS_AND_ACTIVITIES": true,
	"GAMES_TRIVIA": true, "STICKERS_EATING_AND_DRINKING": true,
	"STICKERS_CHARACTERS": true, "MEDICAL": true, "GAMES_PUZZLE": true,
	"GAMES_CASINO": true, "GAMES_FAMILY": true, "STICKERS_PLACES_AND_OBJECTS": true,
	"FOOD_AND_DRINK": true, "GAMES_ADVENTURE": true, "GAMES_BOARD": true,
	"EDUCATION": true, "BOOKS": true, "SPORTS": true, "FINANCE": true,
	"REFERENCE": true, "GAMES_RACING": true, "DEVELOPER_TOOLS": true,
	"GRAPHICS_AND_DESIGN": true, "HEALTH_AND_FITNESS": true, "MUSIC": true,
	"ENTERTAINMENT": true, "TRAVEL": true, "WEATHER": true, "GAMES_WORD": true,
	"STICKERS_CELEBRITIES": true, "LIFESTYLE": true, "GAMES_MUSIC": true,
	"GAMES_ROLE_PLAYING": true, "STICKERS_MOVIES_AND_TV": true,
	"GAMES_CARD": true, "STICKERS_ANIMALS": true, "MAGAZINES_AND_NEWSPAPERS": true,
	"STICKERS_ART": true, "STICKERS_FASHION": true, "UTILITIES": true,
	"STICKERS_GAMING": true, "SHOPPING": true, "NEWS": true,
	"PRODUCTIVITY": true, "GAMES_SIMULATION": true, "STICKERS_KIDS_AND_FAMILY": true,
	"STICKERS_MUSIC": true, "STICKERS_PEOPLE": true, "NAVIGATION": true,
	"PHOTO_AND_VIDEO": true,
}

var ageRatingBoolKeys = map[string]string{
	"advertising": "advertising", "dating_and_relationships": "datingAndRelationships",
	"gambling": "gambling", "health_or_wellness_topics": "healthOrWellnessTopics",
	"loot_box": "lootBox", "messaging_and_chat": "messagingAndChat",
	"parental_controls": "parentalControls", "age_assurance": "ageAssurance",
	"shared_location": "sharedLocation", "social_media": "socialMedia",
	"social_media_age_restricted": "socialMediaAgeRestricted",
	"unrestricted_web_access":     "unrestrictedWebAccess",
	"user_generated_content":      "userGeneratedContent",
}

var ageRatingEnumKeys = map[string]string{
	"alcohol_tobacco_or_drug_use_or_references": "alcoholTobaccoOrDrugUseOrReferences",
	"contests": "contests", "gambling_simulated": "gamblingSimulated",
	"guns_or_other_weapons":                            "gunsOrOtherWeapons",
	"medical_or_treatment_information":                 "medicalOrTreatmentInformation",
	"profanity_or_crude_humor":                         "profanityOrCrudeHumor",
	"sexual_content_graphic_and_nudity":                "sexualContentGraphicAndNudity",
	"sexual_content_or_nudity":                         "sexualContentOrNudity",
	"horror_or_fear_themes":                            "horrorOrFearThemes",
	"mature_or_suggestive_themes":                      "matureOrSuggestiveThemes",
	"violence_cartoon_or_fantasy":                      "violenceCartoonOrFantasy",
	"violence_realistic_prolonged_graphic_or_sadistic": "violenceRealisticProlongedGraphicOrSadistic",
	"violence_realistic":                               "violenceRealistic",
	"kids_age_band":                                    "kidsAgeBand",
	"age_rating_override_v2":                           "ageRatingOverrideV2",
	"korea_age_rating_override":                        "koreaAgeRatingOverride",
	"grac_rating_classification_number":                "gracRatingClassificationNumber",
	"developer_age_rating_info_url":                    "developerAgeRatingInfoUrl",
}

var ageRatingEnumValues = map[string]map[string]bool{
	"kids_age_band":             {"FIVE_AND_UNDER": true, "SIX_TO_EIGHT": true, "NINE_TO_ELEVEN": true},
	"age_rating_override_v2":    {"NONE": true, "NINE_PLUS": true, "THIRTEEN_PLUS": true, "SIXTEEN_PLUS": true, "EIGHTEEN_PLUS": true, "UNRATED": true},
	"korea_age_rating_override": {"NONE": true, "ALL": true, "TWELVE_PLUS": true, "FIFTEEN_PLUS": true, "NINETEEN_PLUS": true},
}

// ageRatingKeyMap returns API camelCase keys from either snake_case YAML keys
// or camelCase keys (export uses snake_case for consistency with the config).
func ageRatingAPIKey(yamlKey string) (string, bool) {
	if v, ok := ageRatingBoolKeys[yamlKey]; ok {
		return v, true
	}
	if v, ok := ageRatingEnumKeys[yamlKey]; ok {
		return v, true
	}
	return "", false
}

func normalizeAppExtras(app *AppConfig, where string) error {
	if app.Categories != nil {
		c := app.Categories
		fields := []struct {
			name  string
			value *string
		}{
			{"primary", &c.Primary}, {"primary_subcategory_one", &c.PrimarySubcategoryOne},
			{"primary_subcategory_two", &c.PrimarySubcategoryTwo}, {"secondary", &c.Secondary},
			{"secondary_subcategory_one", &c.SecondarySubcategoryOne}, {"secondary_subcategory_two", &c.SecondarySubcategoryTwo},
		}
		for _, f := range fields {
			*f.value = strings.TrimSpace(*f.value)
			if *f.value == "" {
				continue
			}
			if !knownAppCategories[*f.value] {
				return fmt.Errorf("%s.categories.%s %q is not a known App Store category id", where, f.name, *f.value)
			}
		}
		if c.Primary == "" && c.Secondary != "" {
			return fmt.Errorf("%s.categories.primary is required when secondary is set", where)
		}
	}
	for key, raw := range app.AgeRating {
		apiKey, ok := ageRatingAPIKey(key)
		if !ok {
			return fmt.Errorf("%s.age_rating.%s is not a known age rating field", where, key)
		}
		if _, isBool := ageRatingBoolKeys[key]; isBool {
			if _, ok := raw.(bool); !ok {
				return fmt.Errorf("%s.age_rating.%s must be true or false", where, key)
			}
			continue
		}
		text, ok := raw.(string)
		if !ok {
			return fmt.Errorf("%s.age_rating.%s must be a string", where, key)
		}
		_ = apiKey
		if allowed, hasEnum := ageRatingEnumValues[key]; hasEnum {
			if !allowed[text] {
				return fmt.Errorf("%s.age_rating.%s has invalid value %q", where, key, text)
			}
		} else if key == "grac_rating_classification_number" || key == "developer_age_rating_info_url" {
			// free-form string / URI
		} else {
			switch text {
			case "NONE", "INFREQUENT_OR_MILD", "FREQUENT_OR_INTENSE", "INFREQUENT", "FREQUENT":
			default:
				return fmt.Errorf("%s.age_rating.%s has invalid value %q", where, key, text)
			}
		}
	}
	if app.ExportCompliance != nil {
		e := app.ExportCompliance
		if strings.TrimSpace(e.AppDescription) == "" {
			return fmt.Errorf("%s.export_compliance.app_description is required", where)
		}
	}
	if app.Signing != nil {
		if err := normalizeSigning(app, where); err != nil {
			return err
		}
	}
	for i := range app.Versions {
		v := &app.Versions[i]
		vw := fmt.Sprintf("%s.versions[%d]", where, i)
		for displayType, items := range v.Screenshots {
			if !screenshotDisplayTypes[displayType] {
				return fmt.Errorf("%s.screenshots display type %q is not known", vw, displayType)
			}
			for j, item := range items {
				if item.Path == "" && item.FileName == "" {
					return fmt.Errorf("%s.screenshots.%s[%d] needs path or file_name", vw, displayType, j)
				}
				if item.Path != "" && item.FileName != "" {
					return fmt.Errorf("%s.screenshots.%s[%d] cannot set both path and file_name", vw, displayType, j)
				}
			}
		}
	}
	return nil
}
