import Foundation

/// One request of `runnir`, one JSON object on stdin (ADR 0009).
struct Request: Decodable {
    enum Op: String, Decodable { case hello, accounts, read, write, delete }
    let op: Op
    var service: String?
    var account: String?
    var accounts: [String]?
    var value: String?
    var label: String?
}

enum Sentence {
    static let unreadable = "The request could not be read."
    static let notOurs = "Runnir's Keychain helper answers only for Runnir's own items."
    static let untrusted = "Runnir's Keychain helper answers only Runnir's own programs, signed by the same team."
    static func failed(_ status: Int32) -> String { "Keychain refused (\(status))." }
}

/// Requests over this are refused: 100 values of 48 KiB fit.
public let maxRequestBytes = 1 << 20
