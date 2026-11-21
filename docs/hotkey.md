# Hotkey helper signing

macOS Accessibility (TCC) keys off the helper's code signature. An ad-hoc signature (`codesign -s -`) gets a new hash on every rebuild, so System Settings asks again after each `make install`.

The Makefile signs `bin/devhub-hotkey` with the identity `devhub-dev` (`SIGN_ID`) when that certificate is in the login keychain.

## Create the certificate

1. Open **Keychain Access**.
2. **Keychain Access → Certificate Assistant → Create a Certificate…**
3. Name: `devhub-dev`
4. Identity Type: **Self Signed Root**
5. Certificate Type: **Code Signing**
6. Create it in the **login** keychain.

Confirm it shows up:

```text
security find-identity -v -p codesigning
```

You should see `"devhub-dev"`. Then `make install` signs with that identity (`--timestamp=none`). If it is missing, make falls back to ad-hoc and prints a warning.

## First signed install

After the first install signed as `devhub-dev`:

1. System Settings → **Privacy & Security → Accessibility**
2. Remove the old **devhub-hotkey** row (the ad-hoc / unsigned one)
3. Add or allow `/Users/<you>/bin/devhub-hotkey` once

Later rebuilds that keep the same identity should not prompt again. `dev hotkey status` reports `signature: devhub-dev (stable)` or `signature: ad-hoc (will re-prompt on rebuild)`.
