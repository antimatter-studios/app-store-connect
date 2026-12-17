# App Store screenshots

`versions[].screenshots` uploads App Store screenshots to the version localization
using the App Store Connect API. Keys are Apple's `screenshotDisplayType` values,
for example `APP_IPHONE_67`, `APP_IPHONE_61`, `APP_IPAD_PRO_3GEN_129`,
`APP_DESKTOP`, `APP_WATCH_ULTRA`, `APP_APPLE_TV` or `APP_APPLE_VISION_PRO`.

```yaml
versions:
  - version: "1.0"
    platform: IOS
    locale: en-US
    screenshots:
      APP_IPHONE_67:
        - screenshots/iphone-67-01.png
        - screenshots/iphone-67-02.png
```

- Relative paths are resolved from the config file directory, not the shell's
  working directory.
- Files are hashed with MD5 (`sourceFileChecksum` as Apple returns it). `asc plan` compares the hash and delivery state
  (`COMPLETE`) with App Store Connect before planning an upload.
- `asc apply` creates the screenshot set if needed, requests upload operations,
  uploads the bytes to Apple's pre-signed URLs, commits the checksum, and waits
  for Apple to finish processing before verifying.
- Screenshots whose file name is reused with a different checksum are replaced;
  screenshots no longer listed under a configured display type are removed.
  Display types not present in the YAML are left untouched.
- `asc export` represents uploaded screenshots as `file_name` plus
  `source_file_checksum` mappings so an exported config can be re-planned
  without local files. Provide a local `path` to change an asset.
- Apple validates dimensions and content: an upload can be accepted and later
  reach `FAILED` with a state error. `asc apply` reports that error instead of
  claiming success.
- The screenshot upload response can be `AWAITING_UPLOAD`/`UPLOAD_COMPLETE`;
  `asc apply` patches `uploaded=true` with `sourceFileChecksum` and waits until
  `assetDeliveryState.state` is `COMPLETE`.

## Manual fallback

If Apple rejects an upload, use **App Store Connect > your app > Distribution >
your version > App Store > Screenshots** and upload the files there. `asc` never
submits the version for review.
