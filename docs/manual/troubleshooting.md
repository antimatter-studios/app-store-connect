# Troubleshooting

## Missing credentials

`asc` reports `ASC_KEY_ID is not set`, `ASC_ISSUER_ID is not set`,
`ASC_KEY_FILE is not set`, or that `ASC_KEY_FILE` is not readable. It never
prints credential values. Export the API key from Trove or your secret manager
to a private file and export the three variables in your shell.

## App not found

`asc` will not create an app record. Follow `asc help app-creation` and create
the app once in App Store Connect, or fix `bundle_id` in the config.

## Build not found or not processed

Build numbers must exist on App Store Connect and be `VALID` (processed). A
`PROCESSING`/`FAILED` pinned build, or `latest_processed` with no processed
build, blocks apply. Wait for processing, upload the build, or update
`build_number` / `marketing_version`.

## Version cannot attach a build

If a version is `READY_FOR_SALE`, `WAITING_FOR_REVIEW` or similar, it is no
longer editable. Use `asc help build-attachment` for the manual App Store
Connect path, or manage the next version instead.

## Config errors

`asc` rejects unknown fields (to catch typos), unquoted float versions such as
`1.0`, undeclared beta group references and unset `${VAR}` references. Fix the
reported key/line and re-run `asc plan`.

## Read-only review first

`asc plan`, `asc status` and `asc export` never mutate App Store Connect. Run
`asc plan` before `asc apply`, and `asc export` to review current state as YAML.
