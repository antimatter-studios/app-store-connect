# Signing: bundle IDs, capabilities and provisioning profiles

`signing:` on an app declares the App Store Connect bundle IDs, capabilities and
provisioning profiles the app and its extensions need.

```yaml
apps:
  homelab-brain:
    name: Homelab Brain
    bundle_id: com.antimatterstudios.homelab.brain
    signing:
      capabilities: [APP_GROUPS]
      identifiers:
        - bundle_id: com.antimatterstudios.homelab.brain.files
          name: Homelab Brain Files
          capabilities: [APP_GROUPS]
      profiles:
        - name: Homelab Brain App Store
          type: IOS_APP_STORE
          certificate_type: IOS_DISTRIBUTION
        - name: Homelab Brain Files App Store
          type: IOS_APP_STORE
          bundle_id: com.antimatterstudios.homelab.brain.files
          certificate_type: IOS_DISTRIBUTION
```

`capabilities` lists App Store Connect capability types (`APP_GROUPS`,
`PUSH_NOTIFICATIONS`, `ASSOCIATED_DOMAINS`, and the other types in the API's
`CapabilityType`). Each identifier registers another bundle ID, such as an
extension's. Each profile names an App Store provisioning profile; its
`bundle_id` defaults to the app's, and its `certificate_type` defaults to
`IOS_DISTRIBUTION`.

## What `asc plan` and `asc apply` do

- read every bundle ID with `GET /v1/bundleIds`;
- create a missing bundle ID with `POST /v1/bundleIds`;
- list capabilities with `GET /v1/bundleIds/{id}/bundleIdCapabilities` and
  enable a missing one with `POST /v1/bundleIdCapabilities`;
- find an active distribution certificate with `GET /v1/certificates`;
- check profiles with `GET /v1/profiles` and create a missing App Store profile
  with `POST /v1/profiles`.

## What the App Store Connect API cannot do

- It has no App Group resource. It can enable the `APP_GROUPS` capability, but it
  cannot create an App Group or attach `group.…` to a bundle ID. Do that in the
  Apple Developer portal (Certificates, IDs & Profiles > Identifiers > Bundle ID >
  App Groups) or with fastlane `produce group` and `produce associate_group`
  (which needs an Apple ID login and 2FA). Then regenerate the profiles so they
  include `com.apple.security.application-groups`.
- `keychain-access-groups` has no capability type in the API; Keychain Sharing
  is an entitlement, not an App ID capability.
- A profile needs an existing active distribution certificate; `asc` does not
  create or revoke certificates automatically.
