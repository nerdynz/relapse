# Shipping Relapse to the Mac App Store

Team: **W3X8RBU8U4** (Josh Cave, Individual). Bundle ID: **nz.co.nerdy.relapse**.

## One-time setup

1. **App ID.** developer.apple.com > Certificates, IDs & Profiles > Identifiers >
   `+` > App IDs > macOS: bundle ID `nz.co.nerdy.relapse` (Explicit), name
   Relapse. Nothing else to enable.
2. **Certificates.** Xcode > Settings > Accounts > the Josh Cave team > Manage
   Certificates > `+`, and add both:
   - **Apple Distribution** (signs the app)
   - **Mac Installer Distribution** (signs the .pkg; it shows in Keychain as
     "3rd Party Mac Developer Installer")

   `security find-identity -v` should then list both. (The Apple Development
   certificate in the keychain has expired: ignore or delete it.)
3. **Provisioning profile.** Identifiers/Profiles > Profiles > `+` > Distribution >
   **Mac App Store Connect**, for `nz.co.nerdy.relapse` and the Apple
   Distribution certificate. Download it to
   `appstore/Relapse.provisionprofile`. Delete and regenerate it whenever the
   certificate is regenerated.
4. **App record.** appstoreconnect.apple.com > Apps > `+` > New App > macOS,
   bundle ID `nz.co.nerdy.relapse`. Fill in the privacy answers: nothing is
   collected, as everything stays on the Mac.
5. Paste `appstore/REVIEW_NOTES.md` into App Review Information > Notes.

## Each release

1. Raise `version` in **both** `mygo.json` and `mygo.appstore.json`. App Store
   Connect will not take the same build twice.
2. `task appstore`: makes `dist/appstore/Relapse.pkg`.
3. Upload it with **Transporter** (Mac App Store, free), or:
   `xcrun altool --upload-package dist/appstore/*.pkg --type macos --apple-id <id> --bundle-id nz.co.nerdy.relapse --bundle-short-version-string 0.2.0 --bundle-version <build> -u <apple-id-email> -p <app-specific-password>`
4. Pick the build in App Store Connect, add screenshots, and submit for review.

## Check before submitting

- `codesign -dvv --entitlements - dist/appstore/Relapse.app` shows the sandbox
  and the Apple Events entitlements.
- Run the build once: Screen Recording works in the sandbox, and the data
  folder is a new one under `~/Library/Containers/nz.co.nerdy.relapse/`,
  so the captures and settings of the DMG build do not carry over.

## What is different from the DMG build

Sandboxed: no Accessibility, so summaries lose the file path of the window in
front (the window title still comes from ScreenCaptureKit). Browser addresses
need the Apple Events exception: see REVIEW_NOTES.md.
