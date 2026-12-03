# Localization of the macOS app

Status: draft for review. Applies to the SwiftUI app in `apps/macos/Runnir`.

## Goal

The app is English only. Add eight UI languages next to English:

| Language | Locale code | Notes |
| --- | --- | --- |
| French (Canada) | `fr-CA` | |
| Spanish (Latin America) | `es-419` | Informal "tú". |
| Russian | `ru` | Four plural forms. |
| German | `de` | Long words: check layout. |
| Swedish | `sv` | |
| Danish | `da` | |
| Norwegian (Bokmål) | `nb` | macOS names it `no`; see Norwegian below. |
| Icelandic | `is` | Not a macOS system language; see Icelandic below. |

The whole UI is in scope: screens, dialogs, dropdowns, menus, help tooltips, accessibility labels, notifications and error texts produced by the app.

## Out of scope

- Text from the Go Core, the MCP server, the GitHub API and run logs stays as it arrives. Places where such text reaches the UI are listed in the PR.
- Documentation, the website and release notes stay in English.
- No right-to-left languages.

## Current state

- No `.xcstrings`, `.strings` or `.lproj`. `knownRegions = (en, Base)`.
- About 470 string literals in SwiftUI calls across 98 Swift files (`Text`, `Button`, `.help`, `Label`, `.accessibilityLabel`, `Section`, `Picker`, `Toggle`, `TextField`).
- `SWIFT_EMIT_LOC_STRINGS = YES` is already set. No `String(localized:)` anywhere.

## Approach

One String Catalog, `apps/macos/Runnir/Resources/Localizable.xcstrings`, with English as the source language. Xcode extracts SwiftUI literals into it. Plural and device variations live in the same file. `.strings` / `.stringsdict` and a custom dictionary were rejected: they lose Xcode extraction and plural support.

### 1. Infrastructure

- Add the catalog to the Runnir target. Add the nine regions to `knownRegions`.
- Check that a user whose preferred language is `fr-FR` or `es-MX` gets `fr-CA` or `es-419`, not English. If macOS does not match them, add the matching `CFBundleLocalizations` entries in `Info.plist`.
- Dev builds (`Runnir Dev`) and release builds use the same catalog.

### 2. Code migration

- Literals passed to SwiftUI initializers that take `LocalizedStringKey` are picked up unchanged.
- A `String` passed to `Text(...)` is not localized. Find each such place (models, view models, notifications, dialogs, dropdown items) and switch it to `LocalizedStringResource` or `String(localized:)`.
- Runnir's own `DropdownMenu`, `DropdownPicker`, `DialogPanel` and `DialogAsker` take localizable parameters instead of `String`. `DropdownTests` keeps passing.
- Interpolated texts become format keys (`%@`, `%lld`); no string concatenation to build sentences.
- Counts use plural variations. Dates, times, durations and numbers use `Locale`-aware formatters.
- Strings that must stay English (identifiers, file names, workflow keywords, log lines) are marked so they are not extracted.

### 3. Translation

- I write the translations. They need a review by native speakers before release; the PR says so, per language.
- Terminology: GitHub and Git terms that developers use as-is stay in English in every language: `workflow`, `run`, `job`, `runner`, `commit`, `pull request`, `branch`, `secret`. Everything else is translated.
- Tone: informal where the language has a choice and software usually uses it (`tú`, `du`). Russian uses "вы" or impersonal forms, as is usual for software.
- Plural rules to fill: Russian `one/few/many/other`; Icelandic `one/other` with the "ends in 1, not 11" rule; the rest `one/other`.

### 4. Norwegian

Ship Bokmål under the `nb` code. Apple's own system uses `no`, which resolves to Bokmål. If `nb` does not match a `no` system language in the test, ship it as `no`. Nynorsk is not included.

### 5. Icelandic

macOS does not offer Icelandic as a system language (Finder ships without it), so a user cannot get it from System Settings. Two ways to make it reachable:

- Ship the translation only. It is used when someone launches with `-AppleLanguages "(is)"`, but no regular user sees it.
- Add a language picker in Settings that lists all nine languages and overrides the system one for the app.

Decision for review: the picker is a new feature (settings, restart or live switch, tests). Default in this spec: ship the translation only and do the picker as a follow-up, because the request is about language support, not a language switcher.

## Tests

- A unit test reads `Localizable.xcstrings` and fails if a key has no translation, an empty one, or a state other than `translated` in any of the eight languages.
- The same test compares placeholders (`%@`, `%lld`, `%1$@`) between English and each language, and checks that every language has the plural forms its rules need.
- A test that the catalog has no keys that no code uses is not included: Xcode already marks stale keys.
- Manual check, per language: launch with `-AppleLanguages` and take screenshots of the main screens and the longest dialogs (German and Russian first for truncation).
- Build and tests as in `AGENTS.md`, with a separate `-derivedDataPath`.

## Order of work

1. Branch `dilbarov/localization` from `main` (the Slint experiment branch is paused and is not the base).
2. Catalog, regions and the localizable-parameter changes in the dropdown and dialog helpers.
3. Migrate non-view strings; extract the catalog; English only builds and tests stay green.
4. Translations, language by language.
5. Catalog test, screenshot pass, fixes for truncation.
6. One PR. Version number and tag are decided when the PR is ready.

## Open points

- Native review of all eight languages before a release.
- The Icelandic picker (see above).
- Which version number this ships in: not decided here.
