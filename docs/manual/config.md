# Configuration and commands

The configuration file (default `app-store-connect.yaml`, or `ASC_CONFIG`, or
`--config PATH`) is a non-secret YAML tree. It can manage multiple apps under
the `apps:` mapping, keyed by short names such as `trove` and `homelab-brain`.

## Top-level shape

- `apps.<key>.name` — display label in plans/logs.
- `apps.<key>.bundle_id` — required App Store Connect bundle identifier.
- `app_store_name`, `sku`, `primary_locale` (`en-US` default).
- `categories`, `age_rating`, `export_compliance`, `metadata` (app-level).
- `signing` — extension/App Store setup: `capabilities`, `identifiers`
  (`bundle_id`, `name`, `capabilities`) and `profiles` (`name`, `type`,
  `bundle_id`, `certificate_type`); see `asc help signing`. App Group container
  association is not in the API and remains a manual Developer Portal step.
- `versions[]` — `version` (quote strings like `"1.0"`), `platform` (`IOS`),
  `locale`, `release_type` (`MANUAL`), `earliest_release_date`,
  `attach_build`, `metadata`, `screenshots`, `review_details`.
- `beta_groups[]` — `name`, `is_internal`, `has_access_to_all_builds`.
- `testers[]` — `email`, `first_name`, `last_name`, `beta_groups`.

Any string value can use `${VAR}` or `${VAR:-default}`; comments are not
expanded. Values can also come from external sources anywhere a string is
expected (app fields, testers/emails, build numbers, metadata, credentials):

```yaml
value: {env: ENV_KEY}
value: {trove: "group/group/item"}
value: {trove: "group/group/item/Field"}
value:
  trove:
    entry: "group/group/item"
    field: "About.KeyID"
key_file:
  trove:
    entry: "group/group/item"
    attachment: "AuthKey.p8"
credentials:
  key_id: {env: ASC_KEY_ID}
  issuer_id: {trove: "group/group/item/About.IssuerID"}
  key_file:
    trove:
      entry: "group/group/item"
      attachment: "AuthKey.p8"
```

- `env` reads the named environment variable; an unset/empty variable is an
  error naming only the variable.
- `trove` scalar runs `trove resolve trove://...` in-process; a trailing
  `/Field` names a non-default field. It needs a vault path (`--trove-vault`,
  `ASC_TROVE_VAULT` or `TROVE_VAULT`) and optional `.env.trove.yaml`
  (`--trove-env` / `ASC_TROVE_ENV`).
- `trove` mapping with `attachment` runs `trove get file` to a private `0600`
  temp file (useful for `key_file`/`private_key`), removed after the run.
- Never put resolved values or credentials in argv/logs; `asc` never prints
  Trove stdout/stderr and masks sourced values as `[redacted]` in plan output.

## Credentials precedence

1. YAML `credentials:` block when present (its values may be literals or
   `{env: ...}` / `{trove: ...}` sources; `private_key` accepts PEM bytes or a
   path).
2. Trove credential lookup: `--trove-vault`, `ASC_TROVE_VAULT`, `TROVE_VAULT`,
   `--trove-entry`/`ASC_TROVE_ENTRY`, `--trove-attachment`/`ASC_TROVE_ATTACHMENT`,
   `--trove-env`/`ASC_TROVE_ENV`, or auto-detected `.env.trove.yaml` with
   `trove` on PATH. `--no-trove`/`ASC_NO_TROVE=1` disables Trove.
3. Flat `ASC_KEY_ID`, `ASC_ISSUER_ID`, `ASC_KEY_FILE`.

## Commands

```sh
asc help                  # list manual topics
asc help <topic>          # read one topic
asc status / asc plan     # read-only diff (automated changes + manual steps)
asc export [--output F]    # current state in config YAML format
asc apply                 # explicitly apply automated changes, then verify
asc apply --wait-build N  # wait for build N to become VALID before applying
```

Select apps with `--app KEY`, `--app "Display Name"`, `--app bundle.id` (repeatable
or comma-separated); omit it to manage all configured apps. `status`/`plan`,
`export` and `help` are read-only and need no credentials except live API reads
for status/plan/export.

## Credentials

Set `ASC_KEY_ID`, `ASC_ISSUER_ID` and `ASC_KEY_FILE` in the environment as the
last fallback. Keep the `.p8` file private (`0600`), export it from your Trove
database or secret manager without echoing it, and never commit it. Tests can use
a fake `trove` executable on PATH and env variables to exercise both sources.
