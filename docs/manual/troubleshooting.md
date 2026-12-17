# Troubleshooting

## Missing credentials

`asc` uses YAML `credentials:` first, then Trove lookup when configured, then
flat `ASC_KEY_ID`, `ASC_ISSUER_ID`, `ASC_KEY_FILE`. If all are absent it names
the missing flat variables only—never their values. For Trove lookup set
`TROVE_VAULT` (or `--trove-vault`), install `trove` on PATH and ensure the
entry has `About.KeyID`, `About.IssuerID` and the p8 attachment. To force flat
environment variables on a machine with Trove, pass `--no-trove`.

## External value source errors

`{env: KEY}` fails when KEY is unset or empty. `{trove: ...}` fails when no
vault is configured (`--trove-vault`/`ASC_TROVE_VAULT`/`TROVE_VAULT`), `trove`
is missing, the entry/field/attachment is missing, or `trove resolve`/`get file`
fails. Error messages include only the reference path, never resolved values or
Trove output. Sourced values are shown as `[redacted]` in plan output.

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
