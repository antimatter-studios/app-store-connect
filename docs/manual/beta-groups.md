# TestFlight beta groups

`apps.<key>.beta_groups[]` declares TestFlight groups by `name`.

## Fields

- `is_internal` (default `true`): internal groups are available to users in
  your App Store Connect team; external groups can invite external testers and
  may need Beta App Review for builds.
- `has_access_to_all_builds` (default `true`): internal groups normally have
  automatic access to all builds.

## Automated apply

- A missing group is created with its name and internal/external type.
- `has_access_to_all_builds` is updated with a beta group PATCH when it differs
  from the desired value.
- `asc` never deletes beta groups and never removes testers from groups.

## Manual fallback

App Store Connect does not allow changing a group from internal to external (or
back) through this tool; `asc` marks that as a blocking manual step.

If the API rejects `has_access_to_all_builds`, set it by hand in:

**App Store Connect > your app > TestFlight > Internal Groups (or External
Groups) > your group > Access to Builds**

The plan/manual step gives the group link and current/desired values.
