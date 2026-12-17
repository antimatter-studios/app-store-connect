# App Store metadata

`metadata` maps on an app or a version are reported as manual steps: `asc` reads
current values where the App Store Connect API exposes them, but does not mutate
store metadata or localisations. Each step gives the current value, desired value,
App Store Connect path and a link.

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

## Unmapped fields

Any other key under `metadata` is not silently ignored. `asc` prints it as a
manual step with its desired value and tells you to set it manually in App Store
Connect. Use the App Store Connect web UI for fields not listed here.

## Reviewing before editing

Run `asc export` to snapshot current readable metadata in the same YAML shape,
diff it with git, edit the desired values and commit. Then run `asc plan` to see
the manual checklist and `asc apply` for any automated changes.
