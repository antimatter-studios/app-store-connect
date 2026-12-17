# API-managed fields and manual-only fields

`asc` automates App Store Connect API operations for version/build/beta-group
management, localizations, screenshots, categories, age rating, review details
and export compliance declarations. Apple limits some operations to the web UI;
those are still reported as manual steps with a link and this topic.

## App categories

`apps.<key>.categories` resolves App Store category IDs (for example `UTILITIES`,
`PRODUCTIVITY`, `BUSINESS`, `EDUCATION`, `GAMES`, `GAMES_PUZZLE`). Subcategory
relationships are validated by Apple against the chosen parent; many top-level
categories (for example `UTILITIES`) currently have no API subcategories. If
Apple returns `ENTITY_ERROR.RELATIONSHIP.INVALID`, omit the subcategory field.

```yaml
categories:
  primary: UTILITIES
  secondary: BUSINESS
```

## Age rating

`apps.<key>.age_rating` maps snake_case keys to `AgeRatingDeclaration` fields:
booleans such as `advertising`, `gambling`, `unrestricted_web_access`,
`user_generated_content`, content enums (`NONE`, `INFREQUENT_OR_MILD`,
`FREQUENT_OR_INTENSE`, `INFREQUENT`, `FREQUENT`) such as
`alcohol_tobacco_or_drug_use_or_references`, `horror_or_fear_themes`,
`violence_cartoon_or_fantasy`, plus `kids_age_band`, `age_rating_override_v2`,
`korea_age_rating_override`, `grac_rating_classification_number` and
`developer_age_rating_info_url`.

```yaml
age_rating:
  advertising: false
  age_assurance: false
  social_media: false
  social_media_age_restricted: false
  unrestricted_web_access: false
  alcohol_tobacco_or_drug_use_or_references: NONE
```

Apple requires the newer `ageAssurance` attribute (and the other current
questionnaire attributes) to be present in a declaration update, even when the
value is `false`; a request missing it fails with
`ENTITY_ERROR.ATTRIBUTE.REQUIRED`.

## App review details

Per version `review_details` creates or updates the App Review contact/demo
information: `contact_first_name`, `contact_last_name`, `contact_phone`,
`contact_email`, `demo_account_required`, `demo_account_name`,
`demo_account_password` and `notes`. Keep the demo password out of git with
`${DEMO_PASSWORD}` and the environment expansion support. Apple requires a
valid `contact_phone` with a leading `+` and country code when creating review
details (otherwise it returns `ENTITY_ERROR.ATTRIBUTE.REQUIRED`/`INVALID`).

```yaml
review_details:
  contact_first_name: Christopher
  contact_email: ${ASC_REVIEW_EMAIL}
  contact_phone: ${ASC_REVIEW_PHONE}
  demo_account_required: false
  notes: "No login needed; open a .kdbx file."
```

## Export compliance

`apps.<key>.export_compliance` can create an `AppEncryptionDeclaration` when the
app has none (`app_description`, `contains_proprietary_cryptography`,
`contains_third_party_cryptography`, `available_on_french_store`). Apple has no
API update endpoint for an existing declaration: `asc` reports a manual step.
Creating a declaration is a legal attestation; review the answers and upload any
required documentation in App Store Connect.

## Manual-only items

These remain web-UI steps and are reported as manual instructions:

- Creating the app record itself (`asc help app-creation`).
- `whats_new` on some version states: Apple can return
  `STATE_ERROR` ("Attribute 'whatsNew' cannot be edited at this time") even on
  `PREPARE_FOR_SUBMISSION`; remove it for that state or set it in the web UI.
  Other version localization fields still apply when `whats_new` is omitted.
- Changing an existing beta group's internal/external type (API cannot change it).
- Updating an existing export compliance declaration.
- App Privacy answers (data collection questionnaire), agreements/tax/banking,
  pricing and availability setup, app review submission and release, custom
  product pages, in-app purchases/subscriptions, TestFlight review details and
  build processing. Apple has no complete API for these workflows or requires a
  submission action that `asc` deliberately never performs.
