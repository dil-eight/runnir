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
