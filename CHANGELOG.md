# Changelog

## v0.4.1 - 2026-12-17

- Scope beta tester lookup to the configured app (`filter[apps]`). App Store
  Connect keeps app-scoped tester records, so the same email on other apps is
  not a duplicate and is left untouched.

## v0.4.0 - 2026-12-17

- Manage App Store Connect metadata/localisations, app categories, age rating,
  App Review details, export compliance declarations and screenshot upload sync
  (checksums, delivery state, export support).
- Add embedded help topics `api-fields` and `screenshots`; update `metadata`,
  `versions`, `config` and `troubleshooting` docs for the new API coverage and
  manual-only areas.
- Keep value-source resolution, redaction, credentials precedence and tests.

## v0.3.0 - 2026-12-17

- Resolve App Store Connect credentials from Trove when configured/available
  (`--trove-vault`, `ASC_TROVE_VAULT`, `TROVE_VAULT`, `.env.trove.yaml`),
  then fall back to flat `ASC_KEY_ID`/`ASC_ISSUER_ID`/`ASC_KEY_FILE`.
- Add `{env: KEY}` and `{trove: "path"}` / `{trove: {entry, field|attachment}}`
  YAML value sources anywhere a config value is expected, including an optional
  `credentials:` block, with in-process `trove resolve`/`get file`, private
  0600 temp files, cleanup and redaction of sourced values in plan output.
- Add `--wait-build NUMBER` / `--wait-timeout DURATION` to wait for a newly
  uploaded build to become VALID before plan/apply/export.
- Handle duplicate App Store Connect tester records without blocking apply (use
  one deterministic record and report the duplicates, never deleting them).
- Use app-scoped `/v1/apps/{id}/appStoreVersions` for version listing.
- Tests cover fake `trove` commands, YAML sources, credential precedence,
  fallback, cleanup, secret masking and build waiting.

## v0.2.0 - 2026-12-17

- Add embedded offline manual (`docs/manual/*.md` via `go:embed`) with
  `asc help` and `asc help <topic>` covering app creation, versions, build
  attachment, beta groups, testers, metadata, configuration and troubleshooting.
- Manual instructions in plan/status/apply now include `Help: asc help <topic>`.
- Add tests that every embedded topic exists and all manual instruction topic
  references resolve.
- Remove an accidentally committed build binary from the repository.

## v0.1.0 - 2026-12-17

- Initial public release of `asc`: multi-app `app-store-connect.yaml` config,
  read-only plan/diff and YAML export, explicit idempotent apply, automated
  App Store Connect API operations with manual instructions for unsupported
  fields, Go tests and cross-platform signed-provenance release pipeline.
