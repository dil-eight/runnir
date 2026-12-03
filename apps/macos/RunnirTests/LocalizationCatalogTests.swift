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

extension LocalizedStringResource {
    /// The text in the language the tests run in (English: see `-testLanguage en`).
    var text: String { String(localized: self) }
}

extension LocalizationCatalog.Entry {
    /// `%@`, `%lld`, `%1$@`… reduced to the conversion letter, sorted.
    static func placeholders(_ text: String) -> [String] {
        let pattern = try! NSRegularExpression(pattern: "%(\\d+\\$)?(l{0,2}|h{0,2})([@dif])")
        let range = NSRange(text.startIndex..., in: text)
        return pattern.matches(in: text, range: range)
            .map { String(text[Range($0.range(at: 3), in: text)!]) }.sorted()
    }

    /// The texts of a language: one plain string, or one text per plural form.
    /// A plural on one argument of several (`substitutions`) counts as plural forms.
    func texts(_ language: String) -> (forms: [String: String], plain: String?)? {
        guard let localization = localization(language) else { return nil }
        func translated(_ unit: Any?) -> String? {
            let unit = (unit as? [String: Any])?["stringUnit"] as? [String: Any] ?? unit as? [String: Any]
            return unit?["state"] as? String == "translated" ? unit?["value"] as? String : nil
        }
        func forms(_ variations: Any?) -> [String: String]? {
            guard let plural = (variations as? [String: Any])?["plural"] as? [String: Any] else { return nil }
            var forms: [String: String] = [:]
            for (form, value) in plural { if let text = translated(value) { forms[form] = text } }
            return forms
        }
        if let substitutions = localization["substitutions"] as? [String: Any],
           let first = substitutions.values.first as? [String: Any], let forms = forms(first["variations"]) {
            return (forms, nil)
        }
        if let text = translated(localization["stringUnit"]) { return ([:], text) }
        if let forms = forms(localization["variations"]) { return (forms, nil) }
        return nil
    }
}

@Suite struct LocalizationCompletenessTests {
    private static let pluralForms: [String: Set<String>] = ["ru": ["one", "few", "many", "other"]]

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
                // A plain text keeps exactly the key's placeholders, unless the key has plural variations
                // of its own in English, where the argument may sit in a form.
                if let plain = texts.plain, entry.localization("en") == nil,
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

@Suite struct LocalizationRuntimeTests {
    /// A plain key with no placeholder, so its translation can be compared with itself.
    private func sampleKey() throws -> String {
        try #require(try LocalizationCatalog.load().keys.first { $0.isTranslatable && !$0.key.contains("%") && $0.key.count > 3 }?.key)
    }

    @Test func theAppBundleHasEveryLanguage() {
        for language in LocalizationCatalog.languages {
            #expect(Bundle.main.localizations.contains(language), "the app bundle lacks \(language)")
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
