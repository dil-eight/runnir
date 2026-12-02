# Localization

The macOS app speaks English (the source) and eight more languages:

| Language | Code |
| --- | --- |
| French (Canada) | `fr-CA` |
| Spanish (Latin America) | `es-419` |
| Russian | `ru` |
| German | `de` |
| Swedish | `sv` |
| Danish | `da` |
| Norwegian (Bokmål) | `nb` |
| Icelandic | `is` |

All strings live in one String Catalog, `apps/macos/Runnir/Resources/Localizable.xcstrings`.

## Add or change a string

1. Write the English text in the code:
   - A literal in `Text`, `Button`, `Label`, `.help` and similar is picked up as it is.
   - A text that travels as a `String` (a model, a notification, an error) is `String(localized: "…")`.
   - A dialog's text is a `LocalizedStringResource` (`DialogAsker.Question`, `DialogPanel`).
   - Data (names, paths, SHAs, GitHub or Core text) is shown with `Text(verbatim:)` or the helpers' `verbatim:` initializers, and is not translated.
   - A count goes into the text (`"\(count) runs"`), and the plural forms go into the catalog. Never build a sentence from `count == 1 ? … : …`.
   - An identifier that is a number (a run number) is interpolated as `String(n)`: interpolated integers are grouped (`1,482`).
2. Build, then extract the keys into the catalog:

   ```bash
   xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination platform=macOS -derivedDataPath build/derived-l10n build
   scripts/localization/extract.sh
   ```

   `xcodebuild` alone never writes keys into the catalog; the script merges what the build found, as the Xcode IDE does.
3. List what is missing and merge translations from JSON (the format is in `scripts/localization/catalog.swift`):

   ```bash
   swift scripts/localization/catalog.swift missing apps/macos/Runnir/Resources/Localizable.xcstrings fr-CA es-419 ru de sv da nb is
   swift scripts/localization/catalog.swift merge apps/macos/Runnir/Resources/Localizable.xcstrings translations.json
   ```

4. `LocalizationCompletenessTests` fails while a key lacks a language, a plural form, or keeps its placeholders.

## Add a language

Add the code to `knownRegions` in the project, to `LocalizationCatalog.languages` in `LocalizationCatalogTests.swift`, translate every key, and run the tests. A regional system language such as `fr-FR` or `es-MX` falls back to `fr-CA` or `es-419` (checked by `LocalizationRuntimeTests`).

## Rules for the translations

- `workflow`, `run`, `job`, `runner`, `commit`, `pull request`, `branch` and `secret` stay in English in every language. `Runnir`, `GitHub`, `Touch ID` and product names are never translated.
- Informal address where the language has a choice and software usually uses it (`tú`, `du`); Russian uses "вы" or impersonal forms.
- Plural forms: `one` and `other` everywhere, `one`, `few`, `many` and `other` for Russian.
- Where a sentence has two numbers, the plural of the second one is a catalog substitution (`Showing %lld of %lld saved runs` in English); other languages put the noun before the numbers instead ("Gesicherte Runs angezeigt: 3 von 12").

## What stays English

- Text that comes from the Go Core, GitHub, `act` and run logs.
- The MCP server's messages (`Mcp*.swift`).
- Documentation, the website and release notes.

## Status

- The translations were written without review by native speakers. Each language needs one before a release, Icelandic and the long legal and security sentences first.
- Norwegian ships as `nb`; macOS's own `no` resolves to it.
- Icelandic is not a macOS system language: it shows only when the app is launched with `-AppleLanguages "(is)"`. A language picker in Settings would make it reachable and is not part of this change.
- Layout was not checked on screen in every language. German and Russian have the longest labels; check them first.
