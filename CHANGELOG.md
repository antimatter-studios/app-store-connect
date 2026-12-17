# Changelog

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
