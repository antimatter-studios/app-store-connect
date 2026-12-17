# TestFlight testers

`apps.<key>.testers[]` declares testers by `email`, with optional `first_name`,
`last_name` and `beta_groups` (names of declared beta groups).

Tester lookup is scoped to the configured app (`filter[apps]`): App Store
Connect keeps a separate beta-tester record per app, so the same email on another
app is not a duplicate and is never modified or deleted by this tool.

## Automated apply

- A missing tester is created and added to the configured beta groups.
- An existing tester is added to any configured group they are not already in.
- Changed `first_name`/`last_name` values are updated.
- `asc` never deletes testers and never removes them from groups not mentioned
  in the config.

Tester states such as `INVITED` or `INSTALLED` are reported for information;
`asc` does not resend invitations or modify tester state.

## If a tester needs to be added or changed by hand

Open **App Store Connect > your app > TestFlight > Internal Groups (or External
Groups) > your group > Testers** and add the email/name from the plan. External
testers must accept the TestFlight invitation email before installing a build.
