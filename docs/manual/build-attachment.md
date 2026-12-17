# Build attachment

`versions[].attach_build` controls which processed build is attached to an App
Store version. Uploading a build to TestFlight is a separate step; `asc` only
attaches an already processed (`VALID`) build to a version.

## Policies

- `strategy: build_number` pins exact `build_number`, optionally with
  `marketing_version` (for example `0.30.0`).
- `strategy: latest_processed` (the default) picks the highest-numbered `VALID`
  processed build, optionally filtered by `marketing_version`. Processing,
  failed or expired states are not chosen.

If the desired build is missing or still `PROCESSING`/`FAILED`, the plan shows an
error and blocks `--apply`; wait for processing or fix the build number/config.

## Automated apply

When a version exists and is editable, `asc apply` attaches the desired build
through the App Store Connect API. Replacing a different attached build is shown
as `replace attached build ...` in the plan; builds themselves are never deleted.

## Manual attachment

If the version is no longer editable (or Apple rejects the API call), open:

**App Store Connect > your app > Distribution > your version > Build**

and choose the build shown in the manual step. The reported `Current:` and
`Desired:` values match the version/build labels shown in App Store Connect.
