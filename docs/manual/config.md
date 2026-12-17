# Configuration and commands

The configuration file (default `app-store-connect.yaml`, or `ASC_CONFIG`, or
`--config PATH`) is a non-secret YAML tree. It can manage multiple apps under
the `apps:` mapping, keyed by short names such as `trove` and `homelab-brain`.

## Top-level shape

- `apps.<key>.name` — display label in plans/logs.
- `apps.<key>.bundle_id` — required App Store Connect bundle identifier.
- `app_store_name`, `sku`, `primary_locale` (`en-US` default).
- `versions[]` — `version` (quote strings like `"1.0"`), `platform` (`IOS`),
  `locale`, `release_type` (`MANUAL`), `attach_build`, `metadata`.
- `beta_groups[]` — `name`, `is_internal`, `has_access_to_all_builds`.
- `testers[]` — `email`, `first_name`, `last_name`, `beta_groups`.

Any string value can use `${VAR}` or `${VAR:-default}`; comments are not
expanded. API credentials are never read from this file.

## Commands

```sh
asc help                  # list manual topics
asc help <topic>          # read one topic
asc status / asc plan     # read-only diff (automated changes + manual steps)
asc export [--output F]    # current state in config YAML format
asc apply                 # explicitly apply automated changes, then verify
```

Select apps with `--app KEY`, `--app "Display Name"`, `--app bundle.id` (repeatable
or comma-separated); omit it to manage all configured apps. `status`/`plan`,
`export` and `help` are read-only and need no credentials except live API reads
for status/plan/export.

## Credentials

Set `ASC_KEY_ID`, `ASC_ISSUER_ID` and `ASC_KEY_FILE` in the environment. Keep
the `.p8` file private (`0600`), export it from your Trove database or secret
manager without echoing it, and never commit it.
