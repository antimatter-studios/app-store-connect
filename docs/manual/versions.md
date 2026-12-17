# App Store versions

A version entry under `apps.<key>.versions[]` describes one App Store version,
for example `version: "1.0"` on platform `IOS`.

## Automated

- If the version does not exist, `asc apply` creates it with the configured
  `platform`, `versionString` (the `version` field) and `releaseType`.
- `release_type` defaults to `MANUAL`, so a version approved by Apple is not
  released automatically. Other accepted values are `AFTER_APPROVAL` and
  `SCHEDULED` (the latter may need an earliest release date in App Store
  Connect).
- Existing versions have `release_type`, `earliest_release_date` and
  `metadata.copyright` updated when they differ.
- Metadata localizations (`description`, `keywords`, `marketing_url`,
  `promotional_text`, `support_url`, `whats_new`) are created or updated via
  the API for the version's `locale`; see `asc help metadata`.
- `asc` never deletes a version and never submits a version for review.

## Version states

Builds can only be attached while a version is editable, such as
`PREPARE_FOR_SUBMISSION`, `DEVELOPER_REJECTED`, `REJECTED`,
`METADATA_REJECTED` or `INVALID_BINARY`. If a version is already
`READY_FOR_SALE`, `WAITING_FOR_REVIEW` or another locked state, `asc` reports
a manual build-attachment step instead of trying to modify it.

## If you need to create or release a version by hand

Use **App Store Connect > your app > Distribution > + Version or Platform**.
After saving, refresh with `asc export` to review the current version list.
