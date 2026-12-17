# App Store metadata

`metadata` maps on an app or a version are managed through the App Store Connect
API where Apple exposes the field. Recognised fields are diffed, planned and
applied (creating a missing localization if needed); unknown keys remain manual
steps with the current value, desired value, App Store Connect path and a link.
App-level keys listed under a version's `metadata` are reported as manual steps
pointing at App Information; move them to `apps.<key>.metadata` to automate them.

## Version metadata fields

Set these in **App Store Connect > your app > Distribution > your version > App
Store**, choosing the version's `locale` (default `en-US`):

| YAML key | App Store Connect field |
| --- | --- |
| `copyright` | **Copyright** (version-level field) |
| `description` | **Description** |
| `keywords` | **Keywords** (comma separated) |
| `marketing_url` | **Marketing URL** |
| `promotional_text` | **Promotional Text** |
| `support_url` | **Support URL** |
| `whats_new` | **What's New** |

## App metadata fields

Set these under **App Store Connect > your app > App Information**, choosing
the app's `primary_locale`:

| YAML key | App Store Connect field |
| --- | --- |
| `subtitle` | **Subtitle** |
| `privacy_policy_url` | **Privacy Policy URL** |
| `privacy_choices_url` | **Privacy Choices URL** |
| `privacy_policy_text` | **Privacy Policy Text** |

## Unmapped fields

Any other key under `metadata` is not silently ignored. `asc` prints it as a
manual step with its desired value and tells you to set it manually in App Store
Connect. Use the App Store Connect web UI for fields not listed here. See
`asc help api-fields` for categories, age rating, review details, export
compliance, screenshots and manual-only areas.

## Reviewing before editing

Run `asc export` to snapshot current readable metadata in the same YAML shape,
diff it with git, edit the desired values and commit. Then run `asc plan` to see
the manual checklist and `asc apply` for any automated changes.
