# macOS signing and notarisation

The release job signs and notarises the macOS binaries with GoReleaser's cross-platform
`notarize.macos` (see `.goreleaser.yaml`). It runs on the Linux runner, before the binaries
are archived. It is off until the `MACOS_SIGN_P12` secret exists.

The same setup serves every CLI tool of the author: one CI-only certificate and one
notarisation key, and the same five secret names in each repository.

## Why a separate certificate for CI

A Developer ID Application certificate belongs to the team, not to an app. Every one has
the same name, `Developer ID Application: <name> (<team>)`. A CI certificate in the login
keychain would sit next to the one that local release scripts use, with the same name, so a
script that picks by name can pick the wrong one. So the CI key is created with `openssl`
and never goes into the keychain. If it leaks, revoke it alone.

Apple allows up to five Developer ID Application certificates per team. Only the Account
Holder can create one.

## Steps

1. Create the key and the certificate signing request (CSR) outside the keychain:

        mkdir -p ~/.apple-signing/cli-tools-ci && chmod 700 ~/.apple-signing ~/.apple-signing/cli-tools-ci
        cd ~/.apple-signing/cli-tools-ci
        (umask 077; openssl genrsa -out cli-tools-ci.key 2048)
        openssl req -new -key cli-tools-ci.key -subj "/CN=<name> CLI tools CI" \
          -out cli-tools-ci.certSigningRequest

   Apple's own route is Keychain Access > Certificate Assistant > Request a Certificate from
   a Certificate Authority. It puts the key in the login keychain, which is what this setup
   avoids.

2. Create the certificate. In [Certificates, Identifiers & Profiles](https://developer.apple.com/account/resources/certificates/list):
   select Certificates, then the add button (+). Under Software, select Developer ID
   Application (not Developer ID Installer), then Continue. Choose the `.certSigningRequest`
   file, then Continue, then Download. Do not double-click the downloaded `.cer`: that installs it in
   the keychain.

3. Make the `.p12` from the key and the certificate. Choose a strong password:

        cd ~/.apple-signing/cli-tools-ci
        openssl x509 -inform DER -in ~/Downloads/<downloaded>.cer -out cli-tools-ci.pem
        openssl pkcs12 -export -inkey cli-tools-ci.key -in cli-tools-ci.pem \
          -name "cli-tools-ci" -out cli-tools-ci.p12

4. Create the notarisation key. It must be a Team key: Apple says individual keys cannot use
   notarytool. In [App Store Connect](https://appstoreconnect.apple.com/access/integrations/api),
   go to Users and Access > Integrations > App Store Connect API. If the page shows only
   Request Access, the team has not turned on the API yet: click it first (Account Holder).
   Then, on the Team Keys tab, select Generate API Key, name it `cli-tools-notary` and give it
   the Developer role. Download the `.p8` (Apple offers it once). Note the Key ID and the
   Issuer ID.

5. Store the five secrets in each repository that signs:

        gh secret set MACOS_SIGN_P12 -R <owner>/<repo> < <(base64 -i cli-tools-ci.p12)
        gh secret set MACOS_SIGN_PASSWORD -R <owner>/<repo>
        gh secret set MACOS_NOTARY_KEY -R <owner>/<repo> < <(base64 -i AuthKey_<KEYID>.p8)
        gh secret set MACOS_NOTARY_KEY_ID -R <owner>/<repo>
        gh secret set MACOS_NOTARY_ISSUER_ID -R <owner>/<repo>

6. Keep the key, the `.p12`, the password and the `.p8` in a password manager. Delete the
   `.p8` from `~/Downloads`.

## Check a signed release

On a Mac, from the downloaded archive:

    codesign -dv --verbose=2 staxdocs

The first `Authority=` line must start with `Developer ID Application`. Then:

    spctl -a -vv -t install staxdocs

It must print `accepted` and `source=Notarized Developer ID`. With `-t execute`, `spctl`
rejects any command-line binary ("the code is valid but does not seem to be an app"), so use
`-t install`. Last, run the binary with the quarantine flag set, as a browser sets it. macOS
must run it without a warning.

Recorded with v0.1.1 on 2026-12-16: both darwin binaries were notarised in about 22 seconds
each; `spctl -t install` accepted them as Notarized Developer ID (v0.1.0: rejected); a
quarantined copy ran.

A bare binary in a `.tar.gz` cannot carry a stapled ticket. macOS checks the notarisation
online on the first run.
