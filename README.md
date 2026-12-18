# app-store-connect (`asc`)

Declarative, reviewable App Store Connect configuration for one or many apps.

`asc` reads a non-secret `app-store-connect.yaml` tree (apps, versions, build
attachment policy, TestFlight beta groups, testers and metadata), compares it to
the live App Store Connect API, and prints either a read-only plan/diff or the
current state exported in the same YAML format. Applying changes is always
explicit (`--apply`). Secrets come from the environment and are never printed or
committed.

## Install / build

```sh
go build -trimpath -o asc .
./asc --help
```

Released binaries are cross-built for macOS, Linux and Windows on amd64/arm64 and
published on GitHub Releases as stable, predictable assets:

```
asc_<version>_darwin_amd64.tar.gz
asc_<version>_darwin_arm64.tar.gz
asc_<version>_linux_amd64.tar.gz
asc_<version>_linux_arm64.tar.gz
asc_<version>_windows_amd64.zip
asc_<version>_windows_arm64.zip
SHA256SUMS
```

Every release asset is covered by GitHub build provenance:

```sh
gh attestation verify asc_0.2.0_darwin_arm64.tar.gz \
  --repo antimatter-studios/app-store-connect \
  --signer-workflow antimatter-studios/app-store-connect/.github/workflows/release.yml
```

Homebrew formula updates are intentionally not automated by this repo's pipeline;
they are done manually/agentically later from stable asset URLs and `SHA256SUMS`.

## Credentials (never committed)

`asc` resolves App Store Connect credentials in this precedence order:

1. **YAML `credentials:` block** if present in the config:
   ```yaml
   credentials:
     key_id:
       env: ASC_KEY_ID
     issuer_id:
       trove: "Apple/AppStoreConnectAPI/AuthKey_967GQ99YDN.p8/About.IssuerID"
     key_file:
       trove:
         entry: "Apple/AppStoreConnectAPI/AuthKey_967GQ99YDN.p8"
         attachment: "AuthKey_967GQ99YDN.p8"
   ```
   `key_file` can also use `{env: ...}` or a literal path; `private_key` can
   hold PEM bytes (literal or sourced) or a path. Values in this block resolve
   from the same `{env: ...}` / `{trove: ...}` sources as any other config value.
2. **Trove credential lookup** (when Trove is configured/available):
   - explicit `--trove-vault PATH` / `ASC_TROVE_VAULT`, or `TROVE_VAULT`
   - Trove entry `--trove-entry PATH` / `ASC_TROVE_ENTRY` (default
     `Apple/AppStoreConnectAPI/AuthKey_967GQ99YDN.p8`)
   - optional `--trove-env PATH` / `ASC_TROVE_ENV`, or an auto-detected
     `.env.trove.yaml` / `.env.trove` in cwd, beside the vault, or in `$HOME`
   - attachment `--trove-attachment NAME` / `ASC_TROVE_ATTACHMENT` (default
     `AuthKey_967GQ99YDN.p8`)
   - detects also `TROVE_SESSION` or a detected env file with `trove` on PATH
   - runs `trove show --json` and `trove get file` in-process; extracts the p8
     attachment to a private `0600` temp file that is removed after the run.
   - `--no-trove` / `ASC_NO_TROVE=1` skips Trove (including auto-detection)
     and uses the flat environment variables.
3. **Flat environment variables** (fallback):
   | Variable | Meaning |
   | --- | --- |
   | `ASC_KEY_ID` | App Store Connect API key ID |
   | `ASC_ISSUER_ID` | App Store Connect issuer ID |
   | `ASC_KEY_FILE` | Path to the `.p8` private key file |

For a Trove-managed homelab setup, keep the key in the Trove database entry
`Apple/AppStoreConnectAPI/AuthKey_967GQ99YDN.p8` (custom fields
`About.KeyID` and `About.IssuerID`, attachment `AuthKey_967GQ99YDN.p8`). Never
echo the key, key ID, issuer ID or resolved values into logs or commit them.
`asc` only reports which variable/source is missing and never prints credential
outputs or subprocess stderr/stdout in errors.

Any string value in the YAML can use `${VAR}` / `${VAR:-default}`, or an
external source mapping:

```yaml
value: {env: ENV_KEY}
value: {trove: "group/group/item"}
value: {trove: "group/group/item/Field"}
credentials:
  key_id: {env: ASC_KEY_ID}
  issuer_id: {trove: "group/group/item/About.IssuerID"}
  key_file:
    trove:
      entry: "group/group/item"
      attachment: "AuthKey.p8"
```

`{env: KEY}` reads the environment variable. `{trove: ...}` runs
`trove resolve trove://...` in-process (no intermediate env export) and requires
a Trove vault (`--trove-vault`, `ASC_TROVE_VAULT` or `TROVE_VAULT`, plus
optional env file). A `trove` mapping with `entry` and `attachment` extracts an
attachment with `trove get file` to a private `0600` temp file, cleaned up after
the run. Values resolved from external sources are masked as `[redacted]` in
plan/status output.

## Multi-app YAML format

A shared ops repo or an individual app repo can hold one file; every app gets its
own tree under `apps:` keyed by a short name:

```yaml
apps:
  trove:
    name: Trove Password Manager
    bundle_id: com.antimatterstudios.trove
    app_store_name: Trove
    sku: trove-password-manager
    primary_locale: en-US
    metadata:
      subtitle: Passwords and secrets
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
          description: "A database manager for KeePass files."
          support_url: "https://github.com/antimatter-studios/trove"
    beta_groups:
      - name: Me
        is_internal: true
        has_access_to_all_builds: true
    testers:
      - email: ${TROVE_ASC_TESTER_EMAIL:-chris.alex.thomas@gmail.com}
        first_name: Christopher
        last_name: Thomas
        beta_groups: [Me]
  homelab-brain:
    name: Homelab Brain
    bundle_id: com.antimatterstudios.homelabbrain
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
      - email: ${HOMELAB_BRAIN_TESTER_EMAIL:-homelab@example.com}
        beta_groups: [Beta]
```

A fuller example lives in [`examples/app-store-connect.yaml`](examples/app-store-connect.yaml).
Quote versions such as `"1.0"`; unquoted floats are rejected by validation.

### Fields and defaults

- `apps.<key>`: `name` (display label), `bundle_id` (required). Optional
  `app_store_name` (defaults to `name`), `sku`, `primary_locale` (default
  `en-US`), `metadata`, `categories`, `age_rating`, `export_compliance`,
  `signing`, `versions`, `beta_groups`, `testers`.
- `signing`: `capabilities` (ASC capability types), `identifiers` (extension
  bundle IDs: `bundle_id`, `name`, `capabilities`) and `profiles` (`name`,
  `type` default `IOS_APP_STORE`, `bundle_id`, `certificate_type` default
  `IOS_DISTRIBUTION`). `asc plan`/`apply` create missing bundle IDs, enable
  missing capabilities and create missing App Store profiles; App Group container
  association is manual (the API cannot attach a group ID). `asc help signing`.
- `versions[].version`: required quoted string. `platform` defaults to `IOS`;
  `locale` defaults to the app's `primary_locale`; `release_type` defaults to
  `MANUAL` (so App Store Connect never auto-releases after review).
  Optional `earliest_release_date`, `metadata`, `screenshots`, `review_details`.
- `categories`: primary/secondary App Store category IDs (e.g. `UTILITIES`).
- `age_rating`: App Store age-rating questionnaire fields (snake_case keys).
- `export_compliance`: encryption declaration for apps without one; existing
  declarations have no API update and are reported as manual steps.
- `versions[].screenshots`: map of `screenshotDisplayType` to local image paths
  (relative to the config file); uploads, checksums and processing are synced.
- `versions[].review_details`: App Review contact/demo fields.
- `versions[].attach_build`:
  - `strategy: latest_processed` (default) picks the highest-numbered `VALID`
    processed build, optionally filtered by `marketing_version`.
  - `strategy: build_number` pins `build_number` (optionally with
    `marketing_version`). Processing/failed/expired states are reported clearly;
    a missing/not-yet-processed build blocks apply.
- `beta_groups[]`: `name` (required), `is_internal` (default `true`),
  `has_access_to_all_builds` (default `true`).
- `testers[]`: `email` (required), optional `first_name`, `last_name`, and
  `beta_groups` (must reference declared beta groups).
- `metadata` maps (app or version): scalar desired values. Recognised fields are
  diffed, planned and applied through the App Store Connect API (creating a
  missing localisation when needed): version `copyright`, `description`,
  `keywords`, `marketing_url`, `promotional_text`, `support_url`, `whats_new`;
  app `subtitle`, `privacy_policy_url`, `privacy_choices_url`,
  `privacy_policy_text`. Any other key is never silently dropped: it is reported
  as a manual step with current/desired values and where to set it. App-level
  keys placed under a version's `metadata` are reported as manual steps pointing
  at App Information.

## Commands

```sh
# Read-only plan/diff for every app (or select one app by key/name/bundle ID)
asc plan
asc plan --app trove
asc plan --app com.antimatterstudios.trove

# Read-only snapshot in the same YAML format (review, diff, commit)
asc export
asc export --app trove --output app-store-connect.yaml
asc export --app trove,homelab-brain > snapshot.yaml

# Explicit apply (idempotent; then verifies and prints remaining manual steps)
asc apply --app trove
asc apply

# Built-in manual, embedded in the binary (no config or credentials needed)
asc help
asc help metadata
asc help app-creation
```

`status` is an alias for `plan`. `--config PATH` chooses the file (default
`ASC_CONFIG` or `app-store-connect.yaml` in the current directory). `--app` is
repeatable and accepts comma-separated selectors; omitted means every configured
app. `plan`/`status`/`export` are read-only and never call POST/PATCH/DELETE.

### Review / change / reapply workflow

1. `asc export --output app-store-connect.yaml` snapshots current live state.
2. `git diff app-store-connect.yaml` reviews what differs.
3. Edit the YAML for the desired state (bundle/version/group/tester/attachment
   policy/metadata) and commit it.
4. `asc plan` shows the exact automated diff and separate manual instructions.
5. `asc apply` applies only the automated changes explicitly, respects the
   safety rules below, then re-plans to verify convergence.
6. Follow the printed manual steps for anything App Store Connect cannot automate.

## Safety and manual instructions

`--apply` is idempotent and re-runs safely. It:

- never deletes the app, a version or testers;
- never removes tester memberships from other groups;
- never submits anything for review;
- creates a missing version, beta group or tester;
- refuses to act on a blocked plan (for example a missing app record, a missing
  or not-yet-processed desired build, or a non-editable version that needs a
  build attached);
- reports app records that do not exist as manual creation instructions instead
  of creating them.

Output separates `Automated:` entries from `Manual:` steps. Manual steps include
the current value (when readable), the exact desired value, the App Store Connect
path (`App Store Connect > ... > section`) and a link where possible. Examples of
manual-only operations:

- creating the app record itself;
- renaming the app or changing internal/external beta group type;
- manual-only metadata/localisation states (for example `whats_new` rejected by
  Apple), existing export compliance declarations, and web-UI-only areas such as
  App Privacy, agreements/tax/banking, pricing, in-app purchases and review
  submission;
- attaching a build to a version that is no longer editable;
- any config field without an API mapping.

Example manual output:

```
  Manual:
    manual version 1.0 > metadata.copyright
           Current: (empty)
           Desired: 2026 Antimatter Studios
           Where:   App Store Connect > Trove > 1.0 > App Store > Copyright
           Link:    https://appstoreconnect.apple.com/apps/<app-id>/distribution/ios/version/1.0
           Help:    asc help metadata
```

## Built-in help (embedded manual)

`asc` embeds the Markdown manual pages in [`docs/manual/`](docs/manual) with
`go:embed`. They work offline, need no config or credentials, and are the same
topics referenced by `Help: asc help <topic>` lines in plan/status/apply manual
steps:

```sh
asc help                  # list every embedded topic
asc help app-creation     # creating the app record manually
asc help versions         # App Store versions and release types
asc help build-attachment # build attachment policy and manual fallback
asc help beta-groups      # TestFlight groups and all-builds access
asc help testers          # TestFlight testers and group membership
asc help metadata         # App Store metadata fields, paths and URLs
asc help api-fields       # categories, age rating, review, export compliance, manual-only items
asc help screenshots      # screenshot display types, uploads, checksums and fallback
asc help config           # YAML shape, commands and credentials
asc help troubleshooting  # missing credentials, builds, config errors
```

### Updating the manual

1. Edit or add a Markdown file in `docs/manual/<topic>.md`. The filename is
   the topic name; the first `# Heading` is the title shown by `asc help`.
2. If a new manual instruction topic is added in `plan.go`, use an existing
   topic name in `AddManual(..., "<topic>")` (or add the new `.md` file).
3. Run `go test ./...` — tests assert all embedded topics exist, are non-empty,
   and that every manual instruction references an embedded topic.
4. Rebuild/release; `go:embed` bakes the updated files into the binary.

## Development

```sh
gofmt -l .
go vet ./...
go test ./...
```

Tests use an in-memory mock App Store Connect client to cover YAML validation,
multi-app selection, read-only planning, apply idempotency, build selection,
export round-tripping, blocked states, manual-instruction output and embedded
help topic/reference consistency. The release
workflow runs the same checks before publishing binaries, `SHA256SUMS`, provenance
attestations and the GitHub Release.

## Caveats

- App metadata and version localisation fields are reported as manual steps rather
  than mutated through the API.
- `has_access_to_all_builds` is updated via the beta group PATCH API; if Apple
  rejects that operation, the same plan also prints a manual fallback instruction.
- Live App Store Connect access was not exercised automatically in CI because no
  credentials are stored there; `asc plan` is the safe read-only live check.
