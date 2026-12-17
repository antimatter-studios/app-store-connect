# App creation

`asc` does not create the app record itself. The app must exist in App Store
Connect before `asc plan` or `asc apply` can manage its versions, builds, beta
groups and testers. When the app is missing, `asc` reports a manual step with
the exact values from the config instead of creating it.

## Create the app by hand

1. Open [App Store Connect > Apps](https://appstoreconnect.apple.com/apps).
2. Click **+** and choose **New App**.
3. Fill in the values shown by the manual step:
   - **Platform**: usually **iOS** (match the app's versions).
   - **Name**: the app's `app_store_name` from the config (display name on
     the App Store).
   - **Primary Language**: the app's `primary_locale` (default `en-US`).
   - **Bundle ID**: the app's `bundle_id`. It must match the Xcode/tauri
     bundle identifier exactly; create it first under **Certificates, IDs &
     Profiles > Identifiers** if it is not listed.
   - **SKU**: the app's `sku`, or any unique internal identifier if the config
     does not set one. A common choice is a lowercase slug such as
     `my-app-ios`.
   - **User Access**: **Full Access** for the account running `asc`.
4. Click **Create**. Re-run `asc plan` afterwards.

## If the app name differs

`asc` treats a different App Store Connect app name as a blocking manual step
because renaming an existing app can affect its store listing. Change it in
**App Store Connect > your app > App Information > Name**, or update
`app_store_name` in the config to match the live app.
