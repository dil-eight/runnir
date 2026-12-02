#!/usr/bin/env swift
import Foundation

// Lists and merges translations of a String Catalog (.xcstrings).
//   catalog.swift missing <catalog> <language>...   keys that lack one of the languages, as JSON
//   catalog.swift merge <catalog> <translations.json>   a file of {"language": "de", "strings": {key: text | {plural form: text} | {template, arg, forms}}}
// See docs/product/localization.md.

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
    do { try (data + Data("\n".utf8)).write(to: URL(fileURLWithPath: path)) } catch { fail("cannot write \(path)") }
}

func isTranslated(_ unit: [String: Any]?) -> Bool {
    unit?["state"] as? String == "translated" && !((unit?["value"] as? String) ?? "").isEmpty
}

func hasTranslation(_ entry: [String: Any], _ language: String) -> Bool {
    guard let localization = (entry["localizations"] as? [String: Any])?[language] as? [String: Any] else { return false }
    if let unit = localization["stringUnit"] as? [String: Any] { return isTranslated(unit) }
    if let plural = (localization["variations"] as? [String: Any])?["plural"] as? [String: Any] {
        return !plural.isEmpty && plural.values.allSatisfy { isTranslated(($0 as? [String: Any])?["stringUnit"] as? [String: Any]) }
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
        out.append(["key": key, "comment": entry["comment"] as? String ?? "", "plural": plural])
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
        } else if let object = value as? [String: Any], let template = object["template"] as? String,
                  let argument = object["arg"] as? Int, let forms = object["forms"] as? [String: String] {
            // The plural is on one argument of several: "Showing %1$lld of %#@arg2@" with the forms of arg2.
            var localization = unit(template)
            localization["substitutions"] = [
                "arg\(argument)": ["argNum": argument, "formatSpecifier": "lld",
                                   "variations": ["plural": forms.mapValues { unit($0) }]],
            ]
            localizations[language] = localization
        } else {
            fail("\(key): a string, an object of plural forms, or {template, arg, forms}")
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
