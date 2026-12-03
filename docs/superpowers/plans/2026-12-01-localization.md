# Localization Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task in this session (the project owner does not use sub-sessions or subagents). Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The macOS app speaks fr-CA, es-419, ru, de, sv, da, nb and is next to English, with the whole UI in one String Catalog.

**Architecture:** One `Localizable.xcstrings` (source `en`) in the Runnir target. SwiftUI literals are extracted by Xcode; app-authored text that travels as a `String` (dropdown and dialog helpers, models, notifications) becomes `LocalizedStringKey` or `LocalizedStringResource`. Data (names, paths, SHAs, log lines) stays verbatim. Hand-rolled `count == 1 ? "x" : "xs"` plurals become catalog plural variations. A Swift script merges translations into the catalog; a Swift Testing suite fails when a language is missing or a placeholder does not match.

**Tech Stack:** Swift 6, SwiftUI, Swift Testing, String Catalog (`.xcstrings`), `xcodebuild`. No new dependencies.

**Spec:** `docs/superpowers/specs/2026-12-01-localization-design.md`

## Global Constraints

- Languages: `fr-CA`, `es-419`, `ru`, `de`, `sv`, `da`, `nb`, `is`, source `en`. Informal "tú" and "du"; Russian "вы" or impersonal forms.
- Keep in English in every language: `workflow`, `run`, `job`, `runner`, `commit`, `pull request`, `branch`, `secret`. Product name `Runnir` is never translated.
- Plural forms required: `ru` → `one`, `few`, `many`, `other`; every other language → `one`, `other` (`many` for fr-CA and es-419 is optional).
- Out of scope, stays English: text from the Go Core, MCP (`Mcp*.swift` files: `McpLocalRuns`, `McpRequests`, `McpRunPanel`, `McpValuesPanel`), GitHub API and logs; docs.
- AGENTS.md rules still apply: own dropdowns and dialogs only (`DropdownTests` must pass); no new dependencies; no backward-compatibility code; no AI attribution in commits (no `Co-Authored-By`, no "Generated with").
- Build and test with a separate DerivedData: `-derivedDataPath build/derived-l10n` (`build/` is git-ignored). Sign any build you launch with `scripts/sign-dev-build.sh`.
- Commit messages: imperative, plain. Branch: `dilbarov/localization` (already created from `main`). One PR.

Commands used throughout (run from the repo root):

```bash
BUILD='xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination platform=macOS -derivedDataPath build/derived-l10n'
$BUILD build
$BUILD test -only-testing:RunnirTests -testLanguage en -testRegion US
```

`-testLanguage en` keeps the English assertions in existing tests valid on a machine whose system language is not English.

## File Structure

- Create `apps/macos/Runnir/Resources/Localizable.xcstrings`: the catalog.
- Create `scripts/localization/catalog.swift`: `missing` and `merge` commands on the catalog.
- Create `apps/macos/RunnirTests/LocalizationCatalogTests.swift`: completeness, placeholder, plural, runtime-resolution tests.
- Modify `apps/macos/Runnir.xcodeproj/project.pbxproj`: file reference, build file, `knownRegions`.
- Modify `apps/macos/Runnir/Features/Desktop/Dropdown.swift`: helpers take localizable text.
- Modify the Swift files listed in Tasks 4 to 8: migration.
- Create `docs/product/localization.md`: how to add a string or a language (short).

---

### Task 0: Commit the spec and this plan

**Files:**
- `docs/superpowers/specs/2026-12-01-localization-design.md`
- `docs/superpowers/plans/2026-12-01-localization.md`

- [ ] **Step 1: Commit**

```bash
git add docs/superpowers/specs/2026-12-01-localization-design.md docs/superpowers/plans/2026-12-01-localization.md
git commit -m "Localization: spec and plan for eight languages"
```

---

### Task 1: Catalog, project wiring, and the tests that guard it

**Files:**
- Create: `apps/macos/Runnir/Resources/Localizable.xcstrings`
- Create: `apps/macos/RunnirTests/LocalizationCatalogTests.swift`
- Create: `scripts/localization/extract.sh`
- Modify: `apps/macos/Runnir.xcodeproj/project.pbxproj` (build files, file references, the Runnir and test groups, `knownRegions`, both build phases)

**Interfaces:**
- Produces: `LocalizationCatalog` (test-only helper type in `LocalizationCatalogTests.swift`) with `static let languages: [String]`, `static func load() throws -> LocalizationCatalog`, `var keys: [Entry]`. Later tasks add tests to the same file.

- [ ] **Step 1: Write the failing tests**

Create `apps/macos/RunnirTests/LocalizationCatalogTests.swift`:

```swift
import Foundation
import Testing
@testable import Runnir

/// The String Catalog in the repository, read as JSON.
struct LocalizationCatalog {
    /// The languages the app ships next to English (the source).
    static let languages = ["fr-CA", "es-419", "ru", "de", "sv", "da", "nb", "is"]

    struct Entry {
        let key: String
        let json: [String: Any]

        var isTranslatable: Bool {
            (json["shouldTranslate"] as? Bool) != false && (json["extractionState"] as? String) != "stale"
        }
        func localization(_ language: String) -> [String: Any]? {
            (json["localizations"] as? [String: Any])?[language] as? [String: Any]
        }
    }

    let sourceLanguage: String
    let keys: [Entry]

    static var url: URL {
        URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .appending(path: "Runnir/Resources/Localizable.xcstrings")
    }

    static func load() throws -> LocalizationCatalog {
        let data = try Data(contentsOf: url)
        let root = try #require(try JSONSerialization.jsonObject(with: data) as? [String: Any])
        let strings = try #require(root["strings"] as? [String: [String: Any]])
        return LocalizationCatalog(
            sourceLanguage: root["sourceLanguage"] as? String ?? "",
            keys: strings.map { Entry(key: $0.key, json: $0.value) }.sorted { $0.key < $1.key })
    }
}

@Suite struct LocalizationCatalogTests {
    @Test func theCatalogIsEnglishFirst() throws {
        let catalog = try LocalizationCatalog.load()
        #expect(catalog.sourceLanguage == "en")
    }

    @Test func theProjectKnowsEveryRegion() throws {
        let project = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .appending(path: "Runnir.xcodeproj/project.pbxproj")
        let text = try String(contentsOf: project, encoding: .utf8)
        let line = try #require(text.split(separator: "\n").first { $0.contains("knownRegions") })
        for language in ["en", "Base"] + LocalizationCatalog.languages {
            #expect(line.contains(language.contains("-") ? "\"\(language)\"" : language), "knownRegions lacks \(language)")
        }
    }
}
```

- [ ] **Step 2: Run the tests to verify they fail**

Run: `$BUILD test -only-testing:RunnirTests/LocalizationCatalogTests -testLanguage en -testRegion US`
Expected: FAIL (the catalog file is missing; `knownRegions` lacks the languages).

- [ ] **Step 3: Create the empty catalog**

`apps/macos/Runnir/Resources/Localizable.xcstrings`:

```json
{
  "sourceLanguage" : "en",
  "strings" : {

  },
  "version" : "1.0"
}
```

- [ ] **Step 4: Wire it into the project**

In `project.pbxproj`:

The test file is listed explicitly too. IDs below are unique in this project (`L00000000000000000000002` is taken by another file).

1. In the PBXBuildFile section (after the line with `T00000000000000000000001`):

```
		LC0000000000000000000A01 /* Localizable.xcstrings in Resources */ = {isa = PBXBuildFile; fileRef = LC0000000000000000000A02 /* Localizable.xcstrings */; };
```

2. In the PBXFileReference section (after the line with `T00000000000000000000002 /* Assets.xcassets */`):

```
		LC0000000000000000000A02 /* Localizable.xcstrings */ = {isa = PBXFileReference; lastKnownFileType = text.json.xcstrings; path = Resources/Localizable.xcstrings; sourceTree = "<group>"; };
```

3. In the `Runnir` group (`A00000000000000000050001`) add `LC0000000000000000000A02` to `children`, after `T00000000000000000000002`.
4. In the Runnir target's Resources phase (`A00000000000000000080001`) add `LC0000000000000000000A01` to `files`.
5. Replace `knownRegions = (en, Base);` with:

```
			knownRegions = (en, Base, "fr-CA", "es-419", ru, de, sv, da, nb, is);
```

6. Add `LOCALIZATION_PREFERS_STRING_CATALOGS = YES;` to both Runnir target build configurations (the two lines containing `SWIFT_EMIT_LOC_STRINGS = YES;`; put it right before that setting).

- [ ] **Step 5: Verify extraction writes keys into the catalog**

`xcodebuild` compiles the catalog but never writes keys into it (only the Xcode IDE does). The build leaves `.stringsdata` files, and `xcstringstool sync` merges them into the catalog, which is what the IDE does. `scripts/localization/extract.sh` wraps it (create it from this listing, `chmod +x`):

```sh
#!/bin/sh
set -eu
cd "$(dirname "$0")/../.."
derived="${1:-build/derived-l10n}"
data="$derived/Build/Intermediates.noindex/Runnir.build/Debug/Runnir.build/Objects-normal/arm64"
[ -d "$data" ] || { echo "no build in $derived: build the Runnir scheme first" >&2; exit 1; }
xcrun xcstringstool sync apps/macos/Runnir/Resources/Localizable.xcstrings --stringsdata "$data"/*.stringsdata
```

Wherever this plan says "build to extract", run `$BUILD build` and then `scripts/localization/extract.sh`. Checked: with the existing code this adds about 620 keys. After checking, put the empty skeleton from Step 3 back so this commit stays small; Task 4 extracts for real.

- [ ] **Step 6: Run the tests to verify they pass**

Run: `$BUILD test -only-testing:RunnirTests/LocalizationCatalogTests -testLanguage en -testRegion US`
Expected: PASS (2 tests).

- [ ] **Step 7: Build and commit**

```bash
$BUILD build
git add apps/macos/Runnir/Resources/Localizable.xcstrings apps/macos/RunnirTests/LocalizationCatalogTests.swift apps/macos/Runnir.xcodeproj/project.pbxproj
git commit -m "Localization: String Catalog and the nine regions"
```

---

### Task 2: The catalog script

Translations are written as JSON files and merged into the catalog, so a few thousand strings do not mean hand-editing a large JSON file.

**Files:**
- Create: `scripts/localization/catalog.swift`

**Interfaces:**
- Produces: `swift scripts/localization/catalog.swift missing <catalog> <language>...` prints a JSON array of `{ "key", "source", "comment", "plural" }` for keys that lack a translation in any of the languages; `plural` is true when the English side has plural variations or the key has two or more numeric placeholders.
- Produces: `swift scripts/localization/catalog.swift merge <catalog> <translations.json>` merges a file of this shape:

```json
{
  "language": "de",
  "strings": {
    "Cancel": "Abbrechen",
    "%lld runs": { "one": "%lld Run", "other": "%lld Runs" }
  }
}
```

A string value sets `stringUnit`; an object sets `variations.plural`. Merge also accepts `"en": {"%lld runs": {"one": "%lld run", "other": "%lld runs"}}` through a file with `"language": "en"` to add the English plural forms. It sets `state` to `translated`, keeps existing keys, writes sorted keys, and exits 1 naming any key in the file that is not in the catalog.

- [ ] **Step 1: Write the script**

```swift
#!/usr/bin/env swift
import Foundation

// Reads and merges a String Catalog (.xcstrings). See docs/product/localization.md.

func fail(_ message: String) -> Never {
    FileHandle.standardError.write(Data((message + "\n").utf8))
    exit(1)
}

func readJSON(_ path: String) -> [String: Any] {
    guard let data = FileManager.default.contents(atPath: path),
          let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any]
    else { fail("cannot read \(path)") }
    return object
}

func writeJSON(_ object: [String: Any], to path: String) {
    guard let data = try? JSONSerialization.data(
        withJSONObject: object, options: [.prettyPrinted, .sortedKeys, .withoutEscapingSlashes])
    else { fail("cannot encode") }
    try? (data + Data("\n".utf8)).write(to: URL(fileURLWithPath: path))
}

func hasTranslation(_ entry: [String: Any], _ language: String) -> Bool {
    guard let localization = (entry["localizations"] as? [String: Any])?[language] as? [String: Any] else { return false }
    if let unit = localization["stringUnit"] as? [String: Any] {
        return unit["state"] as? String == "translated" && !((unit["value"] as? String) ?? "").isEmpty
    }
    if let plural = (localization["variations"] as? [String: Any])?["plural"] as? [String: Any] {
        return !plural.isEmpty && plural.values.allSatisfy {
            let unit = ($0 as? [String: Any])?["stringUnit"] as? [String: Any]
            return unit?["state"] as? String == "translated" && !((unit?["value"] as? String) ?? "").isEmpty
        }
    }
    return false
}

func numericPlaceholders(_ key: String) -> Int {
    let pattern = try! NSRegularExpression(pattern: "%(\\d+\\$)?(l{0,2}|h{0,2})[dif]")
    return pattern.numberOfMatches(in: key, range: NSRange(key.startIndex..., in: key))
}

let arguments = CommandLine.arguments
guard arguments.count >= 4 else { fail("usage: catalog.swift missing <catalog> <language>... | merge <catalog> <translations.json>") }
let catalogPath = arguments[2]
var catalog = readJSON(catalogPath)
var strings = catalog["strings"] as? [String: [String: Any]] ?? [:]

switch arguments[1] {
case "missing":
    let languages = Array(arguments[3...])
    var out: [[String: Any]] = []
    for key in strings.keys.sorted() {
        let entry = strings[key]!
        if (entry["shouldTranslate"] as? Bool) == false || (entry["extractionState"] as? String) == "stale" { continue }
        guard languages.contains(where: { !hasTranslation(entry, $0) }) else { continue }
        let english = (entry["localizations"] as? [String: Any])?["en"] as? [String: Any]
        let plural = english?["variations"] != nil || numericPlaceholders(key) >= 1
        out.append(["key": key, "source": key, "comment": entry["comment"] as? String ?? "", "plural": plural])
    }
    let data = try! JSONSerialization.data(withJSONObject: out, options: [.prettyPrinted, .sortedKeys, .withoutEscapingSlashes])
    print(String(decoding: data, as: UTF8.self))
case "merge":
    let file = readJSON(arguments[3])
    guard let language = file["language"] as? String, let values = file["strings"] as? [String: Any] else { fail("bad translations file") }
    var unknown: [String] = []
    func unit(_ value: String) -> [String: Any] { ["stringUnit": ["state": "translated", "value": value]] }
    for (key, value) in values {
        guard var entry = strings[key] else { unknown.append(key); continue }
        var localizations = entry["localizations"] as? [String: Any] ?? [:]
        if let text = value as? String {
            localizations[language] = unit(text)
        } else if let forms = value as? [String: String] {
            localizations[language] = ["variations": ["plural": forms.mapValues { unit($0) }]]
        } else {
            fail("\(key): a string or an object of plural forms")
        }
        entry["localizations"] = localizations
        strings[key] = entry
    }
    catalog["strings"] = strings
    writeJSON(catalog, to: catalogPath)
    if !unknown.isEmpty { fail("not in the catalog: " + unknown.sorted().joined(separator: ", ")) }
default:
    fail("unknown command \(arguments[1])")
}
```

- [ ] **Step 2: Try it on a scratch catalog**

```bash
mkdir -p build/l10n-scratch
cat > build/l10n-scratch/c.xcstrings <<'EOF'
{ "sourceLanguage" : "en", "strings" : { "Cancel" : {}, "%lld runs" : {} }, "version" : "1.0" }
EOF
cat > build/l10n-scratch/de.json <<'EOF'
{ "language": "de", "strings": { "Cancel": "Abbrechen", "%lld runs": { "one": "%lld Run", "other": "%lld Runs" } } }
EOF
swift scripts/localization/catalog.swift missing build/l10n-scratch/c.xcstrings de
swift scripts/localization/catalog.swift merge build/l10n-scratch/c.xcstrings build/l10n-scratch/de.json
swift scripts/localization/catalog.swift missing build/l10n-scratch/c.xcstrings de
```

Expected: the first `missing` prints two keys (`%lld runs` with `"plural" : true`); the second prints `[ ]`; the merged file has `"state" : "translated"` for `de`.

- [ ] **Step 3: Commit**

```bash
git add scripts/localization/catalog.swift
git commit -m "Localization: a script to list and merge catalog translations"
```

---

### Task 3: Dropdown and dialog helpers take localizable text

`DropdownItem("Cancel")` ends in `Text(title)` with `title: String`, which is shown as is, not looked up. The helpers must take `LocalizedStringKey`, with `verbatim:` for data such as a workflow name or path. `DialogAsker.Question` is built in code with interpolation, so it takes `LocalizedStringResource`.

**Files:**
- Modify: `apps/macos/Runnir/Features/Desktop/Dropdown.swift` (lines 86-90, 149, 253-256, 419-420, 493-520, 549-565, 577-580, 650-672)
- Modify: every caller that passes data to these helpers (found in Step 3)
- Test: `apps/macos/RunnirTests/LocalizationCatalogTests.swift`, `apps/macos/RunnirTests/DropdownTests.swift` (must still pass)

**Interfaces:**
- Produces (rule for every helper below): `init(_ title: LocalizedStringKey, …)` plus `init(verbatim title: String, …)`, stored as `let title: Text`.
- `DropdownItem.init(_:systemImage:detail:monospaced:checked:destructive:action:)` and `init(verbatim:systemImage:detail:monospaced:checked:destructive:action:)`; `detail` becomes `Text?` fed from `LocalizedStringKey?`, with `detailVerbatim: String?` as a second parameter on the verbatim init.
- `DropdownHeader(_ title: LocalizedStringKey)`; `DropdownNote(_ text: LocalizedStringKey)`.
- `DialogAsker.Question.title` and `.message`: `LocalizedStringResource`. `Question` and `DialogChoice` are `Equatable` and synthesize it; `LocalizedStringResource` is `Hashable`, so the synthesis keeps working. If the compiler says otherwise, write `static func ==` comparing `String(localized: a.title)` / `.message` and `choices` / `cancel`.
- `DialogChoice.title: LocalizedStringResource` (memberwise `DialogChoice(title:kind:commandKey:)` is unchanged for callers); `DialogPanel(title: LocalizedStringKey, message: LocalizedStringKey, …)`; `DialogPanel` callers with data use `Text`-free verbatim parameters, by the same `verbatim:` rule.
- `DropdownPicker.Option.title: String` stays a `String` (it is the caller's data or an already resolved string) and `DropdownPicker.init(_ label: LocalizedStringKey, …, placeholder: LocalizedStringKey = "Choose")`.

- [ ] **Step 1: Write the failing test**

Add to `LocalizationCatalogTests.swift`:

```swift
@Suite struct LocalizedHelpersTests {
    @Test @MainActor func aQuestionKeepsItsTextAsLocalizableResources() {
        let name = "Enterprise"
        let question = DialogAsker.Question(
            title: "Remove \(name)?", message: "Runs stay on GitHub.",
            choices: [DialogChoice(title: "Cancel"), DialogChoice(title: "Remove", kind: .destructive)], cancel: 0)
        var german = question.title
        german.locale = Locale(identifier: "de")
        #expect(String(localized: question.title) == "Remove Enterprise?")
        #expect(german.locale.identifier == "de")
        #expect(String(localized: question.choices[1].title) == "Remove")
    }
}
```

- [ ] **Step 2: Run to verify it fails**

Run: `$BUILD test -only-testing:RunnirTests/LocalizedHelpersTests -testLanguage en -testRegion US`
Expected: FAIL to compile (`title` is a `String`, has no `locale`).

- [ ] **Step 3: Change the helpers**

Example for `DropdownItem` (apply the same shape to the others):

```swift
struct DropdownItem: View {
    let title: Text
    var systemImage: String?
    var detail: Text?
    var monospaced = false
    var checked: Bool?
    var destructive = false
    let action: () -> Void
    // …environment properties unchanged…

    init(_ title: LocalizedStringKey, systemImage: String? = nil, detail: LocalizedStringKey? = nil,
         monospaced: Bool = false, checked: Bool? = nil, destructive: Bool = false, action: @escaping () -> Void) {
        self.init(title: Text(title), systemImage: systemImage, detail: detail.map { Text($0) },
                  monospaced: monospaced, checked: checked, destructive: destructive, action: action)
    }

    /// For data: a name, a path, a count already formatted by the caller.
    init(verbatim title: String, systemImage: String? = nil, detailVerbatim: String? = nil,
         monospaced: Bool = false, checked: Bool? = nil, destructive: Bool = false, action: @escaping () -> Void) {
        self.init(title: Text(verbatim: title), systemImage: systemImage, detail: detailVerbatim.map { Text(verbatim: $0) },
                  monospaced: monospaced, checked: checked, destructive: destructive, action: action)
    }

    private init(title: Text, systemImage: String?, detail: Text?, monospaced: Bool, checked: Bool?,
                 destructive: Bool, action: @escaping () -> Void) {
        self.title = title; self.systemImage = systemImage; self.detail = detail
        self.monospaced = monospaced; self.checked = checked; self.destructive = destructive; self.action = action
    }
    // body: replace `Text(title)` by `title`, `Text(detail)` by `detail`
}
```

`DropdownHeader` draws `Text(title.uppercased())`; with a `Text` it becomes `title.textCase(.uppercase)` on the `Text`'s view (`.textCase(.uppercase)` on the `Text`).

- [ ] **Step 4: Fix the callers**

Run: `$BUILD build 2>&1 | grep error:`
For each error, decide by what is passed: app-authored copy → leave as a literal (it becomes a key); data → switch to `verbatim:` (names, relative paths, run titles, branch names, SHAs, anything from `workspace`, `workflow`, `run`, `file`, `preset`, `server`). Find data callers that compile but are wrong because the literal is replaced by a variable:

```bash
grep -rnE 'Dropdown(Item|Header|Note)\((verbatim: )?[a-z]' apps/macos/Runnir | grep -v 'verbatim:'
```

Every hit is a variable passed to a helper that now takes a `LocalizedStringKey` (which Swift will not accept for a `String` variable, so these appear as build errors); each becomes `verbatim:`.

- [ ] **Step 5: Run the tests**

Run: `$BUILD test -only-testing:RunnirTests -testLanguage en -testRegion US`
Expected: PASS, including `DropdownTests` and `LocalizedHelpersTests`.

- [ ] **Step 6: Commit**

```bash
git add -A apps/macos
git commit -m "Localization: dropdown and dialog helpers take localizable text"
```

---

### Task 4: Migrate Authentication, Updates, Settings and the app shell

**Files:**
- Modify: `apps/macos/Runnir/Features/Authentication/*.swift` (1 file), `Features/Updates/*.swift` (5), `Features/Settings/*.swift` (8), `Runnir/App/RunnirApp.swift`, `Runnir/App/Navigation/*.swift`, `Runnir/App/Auth/*.swift`

**The migration rules (the same in Tasks 4 to 8):**

| What the text is | What to write |
| --- | --- |
| A literal in `Text`, `Button`, `Label`, `Toggle`, `Section`, `TextField` prompt, `.help`, `.navigationTitle`, `.accessibilityLabel` | Leave it. Xcode extracts it. |
| A `String` that is app copy and ends in `Text(x)` | Change its type to `LocalizedStringKey` (views) or `LocalizedStringResource` (models, anything that is resolved later), or build it with `String(localized: "…")` if it must stay a `String`. |
| A `String` that is data (a name, path, SHA, number the user typed, log line, GitHub text) | `Text(verbatim: x)`. |
| `count == 1 ? "job" : "jobs"` or `"\(count) job(s)"` | One catalog key with a plural variation (see Task 6). |
| A sentence built by `+` or by joining pieces | One interpolated literal; never assemble a sentence from translated words. |
| `Locale(identifier: "en_US")` pinned on a formatter | Remove the pin so it follows the user's locale (grep: `en_US`). |
| A model that returns a `String` for a view (messages, status lines, help texts) | Keep the type; wrap each literal: `String(localized: "…")`. Dialogs and `DialogAsker.Question` take `LocalizedStringResource` instead (Task 3). A sentence glued from fragments (`a + b`, `"\(x)\(cond ? "is" : "are")"`) becomes one complete literal per variant. |
| An integer that is an identifier (run number, PR number) interpolated into `String(localized:)` or a `LocalizedStringResource` | `\(String(run.runNumber))`. Those interpolations group digits (`#1,482`); counts may stay as they are. |
| A test that compared such a string | Compare `resource.text` (the test helper in `LocalizationCatalogTests.swift`) under `-testLanguage en`. |
| A text the app shows that must stay English (see Global Constraints) | `Text(verbatim: …)` / `String(verbatim:)`; do not put it in the catalog. |

- [ ] **Step 1: List the sites**

```bash
for d in Features/Authentication Features/Updates Features/Settings App/Navigation App/Auth; do
  grep -rnE 'Text\(([a-z][A-Za-z.]*)[,)]|String\(|\+ "|\? "|en_US|NSLocalizedString|"[A-Z][a-z]+ [a-z]' apps/macos/Runnir/$d
done
```

Open each file in the list, apply the rules, and check the whole file once for literals the grep misses: `placeholder:`, `prompt:`, `message:`, `title:`, `help:`.

- [ ] **Step 2: Build to extract, then read the new keys**

Run: `$BUILD build`
Run: `git diff --stat apps/macos/Runnir/Resources/Localizable.xcstrings`
Expected: new `extracted_from_code` entries. Skim the keys: any key that is a name or a path means data went through a literal; fix with `verbatim:`.

- [ ] **Step 3: Run the tests and commit**

```bash
$BUILD test -only-testing:RunnirTests -testLanguage en -testRegion US
git add -A apps/macos
git commit -m "Localization: Authentication, Updates, Settings and the app shell"
```

Expected: PASS. If a test asserts an English sentence that now lives in the catalog, it still passes under `-testLanguage en`.

---

### Task 5: Migrate Desktop views, part A (workspaces, repositories, overview)

**Files (all in `apps/macos/Runnir/Features/Desktop/`):**
`DesktopViews.swift`, `OverviewViews.swift`, `GitHubRepositoriesView.swift`, `GitHubActivityViews.swift`, `GitHubAccessHelp.swift`, `WorkspaceSwitcher.swift`, `WorkspaceValues.swift`, `WorkspaceValuesView.swift`, `StorageNoticeBanner.swift`, `NotificationInbox.swift`, `UnsavedChanges.swift`, `MenuLists.swift`, `MenuBarIcon.swift`, `WorkflowFavorites.swift`, `WorkflowFileNaming.swift`, `BugReport.swift`, `CodeEditor.swift`, `GlobalShortcut.swift`

- [ ] **Step 1: List the sites**

```bash
cd apps/macos/Runnir/Features/Desktop
grep -nE 'Text\(([a-z][A-Za-z.]*)[,)]|String\(|\+ "|\? "|en_US|"[A-Z][a-z]+ [a-z]' \
  DesktopViews.swift OverviewViews.swift GitHubRepositoriesView.swift GitHubActivityViews.swift GitHubAccessHelp.swift \
  WorkspaceSwitcher.swift WorkspaceValues.swift WorkspaceValuesView.swift StorageNoticeBanner.swift NotificationInbox.swift \
  UnsavedChanges.swift MenuLists.swift MenuBarIcon.swift WorkflowFavorites.swift WorkflowFileNaming.swift BugReport.swift \
  CodeEditor.swift GlobalShortcut.swift
```

- [ ] **Step 2: Apply the rules from Task 4**, file by file. Real examples from these files:

`DesktopViews.swift:268` today:

```swift
Label("Open · \(count) \(count == 1 ? "window" : "windows")", systemImage: "macwindow")
```

becomes (a plural key; the English variations and translations are added in Tasks 9 to 12):

```swift
Label("Open · \(count) windows", systemImage: "macwindow")
```

`DesktopViews.swift:921` (`menuTitle`) returns a `String` used as a menu item title and holds a workflow name (data) plus a count (copy):

```swift
private func menuTitle(_ file: LocalWorkflowFile) -> String {
    let name = desktop.favorites.isFavorite(file.relativePath, workspaceID: workspace.id) ? "★ \(file.name)" : file.name
    guard let count = files.problemCount(for: file), count > 0 else { return name }
    return String(localized: "\(name)  ·  \(count) problems")
}
```

(the `\(name)` interpolation is a `%@` placeholder; the translation moves the count and keeps `%@`).

- [ ] **Step 3: Build to extract; review the new keys** (as Task 4, Step 2)

- [ ] **Step 4: Test and commit**

```bash
$BUILD test -only-testing:RunnirTests -testLanguage en -testRegion US
git add -A apps/macos
git commit -m "Localization: workspaces, repositories and the overview"
```

---

### Task 6: Migrate Desktop views, part B (runs, scenarios, local runs, search) and plurals

**Files (all in `apps/macos/Runnir/Features/Desktop/`):**
`RunChanges.swift`, `RunChangeViews.swift`, `RunGraphViews.swift`, `RunInspectorView.swift`, `RunNotifications.swift`, `RunSearch.swift`, `RunSearchModel.swift`, `RunSearchViews.swift`, `RunStatusFilter.swift`, `RunWorkflowSheet.swift`, `WatchedRuns.swift`, `WatchedRunsViews.swift`, `ActivityFreshness.swift`, `ConcurrencyHints.swift`, `DispatchHistory.swift`, `DispatchPresets.swift`, `ManualJobs.swift`, `ScenarioFlow.swift`, `ScenarioFlowViews.swift`, `LocalRun.swift`, `LocalRunViews.swift`, `PullRequestsViews.swift`, `GlobalSearch.swift`, `GlobalSearchViews.swift`
Not touched (English by design): `McpLocalRuns.swift`, `McpRequests.swift`, `McpRunPanel.swift`, `McpValuesPanel.swift`.

- [ ] **Step 1: List plural and formatter sites**

```bash
grep -rnE 'count == 1|\? "(job|run|repositor|window|problem)|" \+ |RelativeDateTimeFormatter|DateFormatter|ByteCountFormatter|\.formatted\(|en_US' \
  apps/macos/Runnir/Features/Desktop | grep -v Mcp
```

- [ ] **Step 2: Turn each hand-rolled plural into one key.** Real examples:

`RunGraphViews.swift:244`:

```swift
// before
return " · \(count) \(count == 1 ? "job" : "jobs")"
// after
return String(localized: " · \(count) jobs")
```

`WatchedRuns.swift:222-232` (both functions become one key each; the English forms live in the catalog as plural variations):

```swift
static func updated(count: Int) -> String {
    String(localized: " · \(count) repositories")
}
static func skipped(_ count: Int) -> String {
    String(localized: "\(count) repositories skipped: Runnir can't read their Actions.")
}
```

`RunChanges.swift` `runnirHelp` pins `formatter.locale = Locale(identifier: "en_US")` with the comment "The sentence is English, so is its time." Remove the pin and the comment; the sentence is now translated, so its time follows the user's locale. The plural pieces of that sentence ("1 run" / "N runs") are separate keys.

For every such key, record it in a note file `build/l10n-scratch/plurals.txt` (key per line); Task 9 adds the English plural variations from this list.

- [ ] **Step 3: Build to extract; review the keys** (as Task 4, Step 2). A key such as `%lld jobs` is right. A key with a single `%@` that is a bare name is a mistake.

- [ ] **Step 4: Test and commit**

```bash
$BUILD test -only-testing:RunnirTests -testLanguage en -testRegion US
git add -A apps/macos
git commit -m "Localization: runs, scenarios, local runs, search and plurals"
```

Expected: PASS. Tests that asserted the old plural strings (`RunChangesTests`, `WatchedRunsTests`, …) keep their English expectations only if the English catalog variations exist: Task 9 adds them before any test relies on them, and until then English falls back to the key text (`%lld jobs` → `3 jobs` for any count). If a test needs `1 job`, move on to Task 9 and come back.

---

### Task 7: Migrate non-view strings (state, notifications, errors)

**Files:**
- Modify: `apps/macos/Runnir/App/AppState.swift`, `apps/macos/Runnir/App/Desktop/*.swift`, `apps/macos/Runnir/Core/*.swift`, `apps/macos/Runnir/IPC/*.swift`

- [ ] **Step 1: List the user-visible strings that are not in a view**

```bash
grep -rnE 'LocalizedError|errorDescription|UNMutableNotificationContent|\.body =|\.title =|\.subtitle =|NSLocalizedString|"[A-Z][a-z]+ [a-z]+' \
  apps/macos/Runnir/App apps/macos/Runnir/Core apps/macos/Runnir/IPC
```

- [ ] **Step 2: Decide per string**

- Shown to the user by the app (notification title and body, `errorDescription` of an error the app raised itself, status words) → `String(localized: "…")`.
- Core or GitHub text passed through (`error.message` from the Core, an HTTP reason) → leave, and list the place in the PR description under "Stays English".
- A key used for identity or comparison (a status raw value, a notification category id, a UserDefaults key) → never localize.

`LocalizedError` implementations: `errorDescription` returns `String(localized: …)`, not a bare literal.

- [ ] **Step 3: Build, test, commit**

```bash
$BUILD test -only-testing:RunnirTests -testLanguage en -testRegion US
git add -A apps/macos
git commit -m "Localization: notifications and the app's own error texts"
```

---

### Task 8: Audit what the grep missed

**Files:** the whole `apps/macos/Runnir` tree.

- [ ] **Step 1: Find strings that are shown but not in the catalog**

Build once, then compare literals with the catalog:

```bash
$BUILD build
swift scripts/localization/catalog.swift missing apps/macos/Runnir/Resources/Localizable.xcstrings de | grep -c '"key"'
grep -rnE 'Text\("[^"]+"\)' apps/macos/Runnir | grep -vE 'verbatim|Mcp' | wc -l
```

The first number is the number of keys waiting for translation; the second is a rough count of `Text` literals. They should be close (keys are shared by repeated literals, so fewer keys than literals). A large gap means files that do not compile into the target or text that is not extracted.

- [ ] **Step 2: Find the rest by running the app in a language that is visibly different**

With the English catalog still untranslated, use the double-length pseudolanguage, which lengthens every *localized* string; any text that stays short is not localized:

```bash
$BUILD build
scripts/sign-dev-build.sh build/derived-l10n/Build/Products/Debug/Runnir\ Dev.app
open -n build/derived-l10n/Build/Products/Debug/Runnir\ Dev.app --args -NSDoubleLocalizedStrings YES
```

Walk every screen (overview, a run, a run's graph, job log, search, scenario flow, local run, workflow sheet, values, settings tabs, the menu bar menu, a delete confirmation, the unsaved changes dialog) and write down every text that is not doubled. Fix each with the rules in Task 4. Use the computer-use `app_screenshot` on "Runnir Dev" to keep a record.

- [ ] **Step 3: Test and commit**

```bash
$BUILD test -only-testing:RunnirTests -testLanguage en -testRegion US
git add -A apps/macos
git commit -m "Localization: texts the first pass missed"
```

---

### Task 9: Completeness tests, English plural forms, and the first language

The completeness tests go in first; they fail until all eight languages are done, so mark the languages not yet translated with `withKnownIssue` only if the PR must be pushed earlier. In this plan they simply stay red until Task 13.

**Files:**
- Modify: `apps/macos/RunnirTests/LocalizationCatalogTests.swift`
- Modify: `apps/macos/Runnir/Resources/Localizable.xcstrings`
- Create (not committed): `build/l10n-scratch/en.json`, `build/l10n-scratch/fr-CA.json`

- [ ] **Step 1: Add the completeness, placeholder and plural tests**

Append to `LocalizationCatalogTests.swift`:

```swift
extension LocalizationCatalog.Entry {
    /// `%@`, `%lld`, `%1$@`… reduced to the conversion letter, sorted.
    static func placeholders(_ text: String) -> [String] {
        let pattern = try! NSRegularExpression(pattern: "%(\\d+\\$)?(l{0,2}|h{0,2})([@dif])")
        let range = NSRange(text.startIndex..., in: text)
        return pattern.matches(in: text, range: range)
            .map { String(text[Range($0.range(at: 3), in: text)!]) }.sorted()
    }

    /// The texts of a language: one for a plain string, one per plural form otherwise.
    func texts(_ language: String) -> (forms: [String: String], plain: String?)? {
        guard let localization = localization(language) else { return nil }
        if let unit = localization["stringUnit"] as? [String: Any], unit["state"] as? String == "translated" {
            return ([:], unit["value"] as? String)
        }
        if let plural = (localization["variations"] as? [String: Any])?["plural"] as? [String: Any] {
            var forms: [String: String] = [:]
            for (form, value) in plural {
                let unit = (value as? [String: Any])?["stringUnit"] as? [String: Any]
                if unit?["state"] as? String == "translated" { forms[form] = unit?["value"] as? String }
            }
            return (forms, nil)
        }
        return nil
    }
}

@Suite struct LocalizationCompletenessTests {
    private static let pluralForms: [String: Set<String>] = [
        "ru": ["one", "few", "many", "other"],
    ]

    @Test func everyKeyIsTranslatedInEveryLanguage() throws {
        let catalog = try LocalizationCatalog.load()
        var problems: [String] = []
        for entry in catalog.keys where entry.isTranslatable {
            for language in LocalizationCatalog.languages {
                guard let texts = entry.texts(language) else { problems.append("\(language): \(entry.key)"); continue }
                if let plain = texts.plain, plain.isEmpty { problems.append("\(language): empty \(entry.key)") }
                if texts.plain == nil {
                    let needed = Self.pluralForms[language] ?? ["one", "other"]
                    let missing = needed.subtracting(texts.forms.filter { !$0.value.isEmpty }.keys)
                    if !missing.isEmpty { problems.append("\(language): \(entry.key) lacks \(missing.sorted())") }
                }
            }
        }
        #expect(problems.isEmpty, "\(problems.count) problems, first: \(problems.prefix(10))")
    }

    @Test func placeholdersSurviveTranslation() throws {
        let catalog = try LocalizationCatalog.load()
        var problems: [String] = []
        for entry in catalog.keys where entry.isTranslatable {
            let source = Set(LocalizationCatalog.Entry.placeholders(entry.key))
            for language in LocalizationCatalog.languages {
                guard let texts = entry.texts(language) else { continue }
                if let plain = texts.plain,
                   LocalizationCatalog.Entry.placeholders(plain) != LocalizationCatalog.Entry.placeholders(entry.key) {
                    problems.append("\(language): \(entry.key)")
                }
                // A plural form may leave the number out ("Один запуск"), but may not invent a placeholder.
                for (form, text) in texts.forms where !Set(LocalizationCatalog.Entry.placeholders(text)).isSubset(of: source) {
                    problems.append("\(language)/\(form): \(entry.key)")
                }
            }
        }
        #expect(problems.isEmpty, "\(problems.count) problems, first: \(problems.prefix(10))")
    }
}
```

- [ ] **Step 2: Run to see the red state**

Run: `$BUILD test -only-testing:RunnirTests/LocalizationCompletenessTests -testLanguage en -testRegion US`
Expected: FAIL, `everyKeyIsTranslatedInEveryLanguage` lists the untranslated keys.

- [ ] **Step 3: Add the English plural forms**

For each key in `build/l10n-scratch/plurals.txt` write `build/l10n-scratch/en.json`:

```json
{
  "language": "en",
  "strings": {
    "%lld jobs": { "one": "%lld job", "other": "%lld jobs" },
    "%lld repositories skipped: Runnir can't read their Actions.": {
      "one": "%lld repository skipped: Runnir can't read its Actions.",
      "other": "%lld repositories skipped: Runnir can't read their Actions."
    }
  }
}
```

(Use the keys the build actually extracted; copy them from `swift scripts/localization/catalog.swift missing … en`.)

```bash
swift scripts/localization/catalog.swift merge apps/macos/Runnir/Resources/Localizable.xcstrings build/l10n-scratch/en.json
$BUILD test -only-testing:RunnirTests -testLanguage en -testRegion US
```

Expected: English tests that assert singular forms (`1 job`) now pass.

- [ ] **Step 4: Translate fr-CA**

```bash
swift scripts/localization/catalog.swift missing apps/macos/Runnir/Resources/Localizable.xcstrings fr-CA > build/l10n-scratch/fr-CA.todo.json
```

Read the todo file in batches of about 100 keys, write `build/l10n-scratch/fr-CA.json` in the format from Task 2, following the Global Constraints (keep the listed English terms; use the wording of macOS fr-CA, with infinitives for buttons and menu items, which avoids choosing between "tu" and "vous"; "courriel" for email, "téléverser" for upload; Canadian punctuation: no space before `?` `!` `;`, a space before `:`). Keep `%@`, `%lld`, `·`, `…` and the `★` exactly. Then:

```bash
swift scripts/localization/catalog.swift merge apps/macos/Runnir/Resources/Localizable.xcstrings build/l10n-scratch/fr-CA.json
swift scripts/localization/catalog.swift missing apps/macos/Runnir/Resources/Localizable.xcstrings fr-CA
```

Expected: the second command prints `[ ]`; the merge exits 0 (a non-zero exit names keys that are not in the catalog: fix the typo in the JSON).

- [ ] **Step 5: Commit**

```bash
git add apps/macos/RunnirTests/LocalizationCatalogTests.swift apps/macos/Runnir/Resources/Localizable.xcstrings
git commit -m "Localization: completeness tests, English plural forms, French (Canada)"
```

---

### Task 10: es-419 and ru

**Files:** `apps/macos/Runnir/Resources/Localizable.xcstrings`; scratch `build/l10n-scratch/es-419.json`, `ru.json`.

- [ ] **Step 1: es-419.** List with `missing … es-419`, translate with "tú" and Latin American vocabulary ("computadora", "archivo", "configuración", "ajustes" for Settings as macOS es-419 does), merge, and check `missing` is `[ ]`.

- [ ] **Step 2: ru.** List with `missing … ru`. Plural keys need four forms: `one` (1, 21, 101…), `few` (2-4, 22-24…), `many` (0, 5-20, 25-30…), `other` (fractions, rarely used). Example:

```json
"%lld repositories": { "one": "%lld репозиторий", "few": "%lld репозитория", "many": "%lld репозиториев", "other": "%lld репозитория" }
```

`job`, `run` and the other kept English terms are not declined: write the form around them (`"%lld job"` in all four forms is acceptable when the sentence has no Russian noun to agree with it). Use "вы" or impersonal forms.

- [ ] **Step 3: Run the tests**

Run: `$BUILD test -only-testing:RunnirTests/LocalizationCompletenessTests -testLanguage en -testRegion US`
Expected: still FAIL for de, sv, da, nb, is only; no `fr-CA`, `es-419` or `ru` lines in the message.

- [ ] **Step 4: Commit**

```bash
git add apps/macos/Runnir/Resources/Localizable.xcstrings
git commit -m "Localization: Spanish (Latin America) and Russian"
```

---

### Task 11: de, sv, da

Same loop as Task 10 for each language (`missing`, write `<lang>.json`, `merge`, `missing` is `[ ]`). Language notes:

- **de**: "du" for software informal; compound nouns are long, so prefer short forms (`Einstellungen`, `Abbrechen`). Plurals `one`/`other`.
- **sv**: "du"; keep Apple's wording ("Inställningar", "Avbryt"). Plurals `one`/`other`.
- **da**: "du"; ("Indstillinger", "Annuller"). Plurals `one`/`other`.

- [ ] **Step 1: de** — translate, merge, verify.
- [ ] **Step 2: sv** — translate, merge, verify.
- [ ] **Step 3: da** — translate, merge, verify.
- [ ] **Step 4: Commit**

```bash
git add apps/macos/Runnir/Resources/Localizable.xcstrings
git commit -m "Localization: German, Swedish and Danish"
```

---

### Task 12: nb and is

- **nb** (Bokmål): "du"; ("Innstillinger", "Avbryt"); plurals `one`/`other`. Not Nynorsk.
- **is**: use the neutral imperative for buttons, as Apple's Icelandic does. Plurals are `one`/`other`, and Icelandic `one` covers every number ending in 1 except 11 (1, 21, 31, 101…), so the `one` text must read correctly for 21 as well as for 1.

- [ ] **Step 1: nb** — translate, merge, verify.
- [ ] **Step 2: is** — translate, merge, verify.
- [ ] **Step 3: Run the completeness tests**

Run: `$BUILD test -only-testing:RunnirTests/LocalizationCompletenessTests -testLanguage en -testRegion US`
Expected: PASS (both tests).

- [ ] **Step 4: Commit**

```bash
git add apps/macos/Runnir/Resources/Localizable.xcstrings
git commit -m "Localization: Norwegian (Bokmål) and Icelandic"
```

---

### Task 13: Language matching and runtime resolution tests

**Files:**
- Modify: `apps/macos/RunnirTests/LocalizationCatalogTests.swift`
- Maybe modify: `apps/macos/Runnir/Info.plist`

- [ ] **Step 1: Write the tests**

```swift
@Suite struct LocalizationRuntimeTests {
    /// A plain key with no placeholder, so its translation can be compared with itself.
    private func sampleKey() throws -> String {
        try #require(try LocalizationCatalog.load().keys.first { $0.isTranslatable && !$0.key.contains("%") && $0.key.count > 3 }?.key)
    }

    @Test func theAppBundleHasEveryLanguage() throws {
        let bundle = Bundle.main
        for language in LocalizationCatalog.languages {
            #expect(bundle.localizations.contains(language), "the app bundle lacks \(language)")
        }
    }

    @Test func aKeyResolvesInEveryLanguageBundle() throws {
        let key = try sampleKey()
        for language in LocalizationCatalog.languages {
            let path = try #require(Bundle.main.path(forResource: language, ofType: "lproj"), "no \(language).lproj")
            let bundle = try #require(Bundle(path: path))
            #expect(bundle.localizedString(forKey: key, value: "MISSING", table: nil) != "MISSING", "\(language) lacks \(key)")
        }
    }

    @Test func nearbyRegionsLandOnOurLanguages() {
        let ours = Bundle.main.localizations
        let cases = [("fr-FR", "fr-CA"), ("fr-CA", "fr-CA"), ("es-MX", "es-419"), ("es-AR", "es-419"),
                     ("nb-NO", "nb"), ("no", "nb"), ("de-AT", "de"), ("sv-FI", "sv"), ("is-IS", "is"), ("ru-RU", "ru")]
        for (preferred, expected) in cases {
            let picked = Bundle.preferredLocalizations(from: ours, forPreferences: [preferred]).first
            #expect(picked == expected, "\(preferred) picks \(picked ?? "nothing"), expected \(expected)")
        }
    }
}
```

- [ ] **Step 2: Run**

Run: `$BUILD test -only-testing:RunnirTests/LocalizationRuntimeTests -testLanguage en -testRegion US`
Expected: `theAppBundleHasEveryLanguage` and `aKeyResolvesInEveryLanguageBundle` PASS. `nearbyRegionsLandOnOurLanguages` may FAIL for some cases (typically `no` → `nb`, `fr-FR` → `fr-CA`).

- [ ] **Step 3: Fix matching only where a case fails**

For each failing pair, declare the mapping in `apps/macos/Runnir/Info.plist` (inside `<dict>`):

```xml
	<key>CFBundleLocalizations</key>
	<array>
		<string>en</string><string>fr-CA</string><string>es-419</string><string>ru</string>
		<string>de</string><string>sv</string><string>da</string><string>nb</string><string>is</string>
	</array>
```

Re-run. If `no` still does not pick `nb`, ship Bokmål under `no` too: rename the catalog language `nb` → `no` in the catalog JSON (`"nb"` keys), in `LocalizationCatalog.languages`, `knownRegions` and the test table, and re-run the whole suite. Record the outcome in `docs/product/localization.md` (Task 15).

- [ ] **Step 4: Commit**

```bash
git add -A apps/macos
git commit -m "Localization: language matching and runtime tests"
```

---

### Task 14: Layout and screenshot pass

**Files:** SwiftUI views where text is cut off (found in Step 2).

- [ ] **Step 1: Build, sign and launch in each language**

```bash
$BUILD build
APP="build/derived-l10n/Build/Products/Debug/Runnir Dev.app"
scripts/sign-dev-build.sh "$APP"
for lang in de ru fr-CA es-419 sv da nb is; do
  open -n "$APP" --args -AppleLanguages "($lang)" -AppleLocale "$lang"
  # take screenshots of the screens below, then quit the app
done
```

- [ ] **Step 2: Screens to capture in `de` and `ru` first (longest), then the rest**

Overview, the sidebar, a run with its graph, the job log with search, the scenario flow, a local run panel, the workflow sheet, workspace values, each Settings tab, the menu bar menu, a destructive confirmation, the unsaved changes dialog, a dropdown with the longest items. Use `app_screenshot` on "Runnir Dev". In every screenshot look for: text still in English (a miss: go back to Task 8), a truncated word in a button or tab, a clipped dialog button, a `%@` or `%lld` showing, a plural that reads wrong.

- [ ] **Step 3: Fix truncation**

Prefer fixes that do not change English: `.lineLimit(2)` or `.fixedSize(horizontal: false, vertical: true)` where a label may wrap; `minWidth` instead of a fixed `width` on a button or tab (grep `\.frame\(width: \d+` in the views that overflow, such as the `width: 170` of the local-run lane status); `.layoutPriority`. Where a translation is simply too long for a tight control, shorten the translation, not the layout.

- [ ] **Step 4: Rebuild, test, commit**

```bash
$BUILD build
$BUILD test -only-testing:RunnirTests -testLanguage en -testRegion US
git add -A apps/macos
git commit -m "Localization: layout fixes found in German and Russian"
```

---

### Task 15: Documentation, full checks, PR

**Files:**
- Create: `docs/product/localization.md`

- [ ] **Step 1: Write the page** (keep it short, English)

It states: the languages and codes; that the catalog is `apps/macos/Runnir/Resources/Localizable.xcstrings`; how to add a string (write the literal, build, run `catalog.swift missing`, translate, `merge`); how to add a language (add the code to `knownRegions`, to `LocalizationCatalog.languages`, to `CFBundleLocalizations` if needed, translate everything, run the tests); the English terms that are never translated; what stays English (Core, MCP, GitHub, logs); that translations were written without a native review and are marked for it; that Icelandic is not a macOS system language and is reachable only with `-AppleLanguages "(is)"`; the Bokmål outcome from Task 13.

- [ ] **Step 2: Run every check from AGENTS.md**

```bash
$BUILD build
$BUILD test -only-testing:RunnirTests -testLanguage en -testRegion US
(cd core && go test ./... && go vet ./... && go build ./...)
```

Expected: all green (the Core was not changed; the run only confirms it).

- [ ] **Step 3: Commit, push, open one PR**

```bash
git add docs/product/localization.md
git commit -m "Localization: how to add a string or a language"
git push -u origin dilbarov/localization
gh pr create --title "Eight UI languages next to English" --body-file build/l10n-scratch/pr.md
```

`build/l10n-scratch/pr.md` states: the languages; what stays English (list from Task 7); that translations need a native review per language; Icelandic reachability and the follow-up for an in-app language picker; the Norwegian outcome. No AI attribution lines.

- [ ] **Step 4:** After the PR is open, call the ccd_pr `get_status` tool and `bind_pr` if it does not report the PR; do not poll CI yourself.

---

## Self-Review

- **Spec coverage:** goal and eight languages (Tasks 1, 9-12); infrastructure and region matching (1, 13); code migration and helper changes (3-8); plurals and formatters (6, 9); out-of-scope items (Global Constraints, 7, 15); Norwegian and Icelandic notes (13, 15); tests: catalog completeness, placeholders, plural forms, screenshots (9, 13, 14); order of work and one PR (all, 15). Terminology and tone (Global Constraints, 10-12). The Icelandic picker is a follow-up named in the spec and in the PR text, not a task.
- **Placeholders:** none left; the migration tasks give the rule table, the exact greps, and real before/after code from the repository. The translation volume is handled by the Task 2 script rather than listed in the plan.
- **Type consistency:** `LocalizationCatalog` (Task 1) is used in Tasks 9 and 13; `catalog.swift missing/merge` (Task 2) is used in Tasks 9-12; helper initializers (Task 3) are used by the migration tasks as `verbatim:`.
- **Known gap to check at execution:** whether `xcodebuild build` writes extracted keys into the catalog (Task 1, Step 5) and whether `no` matches `nb` (Task 13).
