import Foundation
import Testing
@testable import KeychainHelper

final class FakeStore: KeychainStore, @unchecked Sendable {
    var items: [String: [String: String]] = [:]
    var refuse: Set<String> = []
    func accounts(service: String) throws -> [String] { (items[service] ?? [:]).keys.sorted() }
    func read(service: String, account: String) throws -> String? {
        if refuse.contains(account) { throw KeychainFailure(status: -25293) }
        return items[service]?[account]
    }
    func write(service: String, account: String, value: String, label: String) throws { items[service, default: [:]][account] = value }
    func delete(service: String, account: String) throws { items[service]?[account] = nil }
}

let prefix = "com.runnir.app.dev"

func answer(_ request: String, store: FakeStore = FakeStore(), parentTrusted: Bool = true) -> [String: Any] {
    let helper = Helper(prefix: prefix, store: store, parentIsTrusted: { parentTrusted })
    let data = helper.answer(Data(request.utf8))
    return (try? JSONSerialization.jsonObject(with: data)) as? [String: Any] ?? [:]
}

@Test func helloNamesTheVersionAndPrefix() {
    let out = answer(#"{"op":"hello"}"#)
    #expect(out["version"] as? Int == 1)
    #expect(out["prefix"] as? String == prefix)
}

@Test func valuesAreWrittenListedReadAndDeleted() {
    let store = FakeStore()
    let service = prefix + ".run-values.11111111-1111-1111-1111-111111111111"
    _ = answer(#"{"op":"write","service":"\#(service)","account":"secret:API_KEY","value":"s3cret","label":"l"}"#, store: store)
    #expect(answer(#"{"op":"accounts","service":"\#(service)"}"#, store: store)["accounts"] as? [String] == ["secret:API_KEY"])
    let read = answer(#"{"op":"read","service":"\#(service)","accounts":["secret:API_KEY","vars:NONE"]}"#, store: store)
    #expect(read["values"] as? [String: String] == ["secret:API_KEY": "s3cret"])
    #expect(read["refused"] as? [String] == [])
    _ = answer(#"{"op":"delete","service":"\#(service)","account":"secret:API_KEY"}"#, store: store)
    #expect(store.items[service]?.isEmpty == true)
}

@Test func aRefusedReadIsListedWithoutItsValue() {
    let store = FakeStore()
    let service = prefix + ".github"
    store.items[service] = ["oauth-token": "x"]
    store.refuse = ["oauth-token"]
    let read = answer(#"{"op":"read","service":"\#(service)","accounts":["oauth-token"]}"#, store: store)
    #expect(read["refused"] as? [String] == ["oauth-token"])
    #expect((read["values"] as? [String: String])?.isEmpty == true)
}

@Test func otherServicesAreRefused() {
    for service in ["com.runnir.app.run-values.x", "com.apple.something", prefix + ".githubx", prefix, prefix + ".run-values."] {
        let out = answer(#"{"op":"accounts","service":"\#(service)"}"#)
        #expect(out["error"] as? String == "Runnir's Keychain helper answers only for Runnir's own items.")
    }
}

@Test func anUntrustedParentGetsNothing() {
    let out = answer(#"{"op":"hello"}"#, parentTrusted: false)
    #expect(out["error"] as? String == "Runnir's Keychain helper answers only Runnir's own programs, signed by the same team.")
}

@Test func garbageIsRefused() {
    #expect(answer("not json")["error"] as? String == "The request could not be read.")
    #expect(answer(#"{"op":"steal"}"#)["error"] as? String == "The request could not be read.")
    #expect(answer(#"{"op":"write","service":"\#(prefix).github","account":"a"}"#)["error"] as? String == "The request could not be read.")
}

@Test func anOversizedRequestIsRefused() {
    let big = #"{"op":"hello","value":""# + String(repeating: "x", count: 1 << 20) + #""}"#
    #expect(answer(big)["error"] as? String == "The request could not be read.")
}

@Test func aKeychainFailureNamesOnlyItsStatus() {
    final class Failing: KeychainStore, @unchecked Sendable {
        func accounts(service: String) throws -> [String] { throw KeychainFailure(status: -34018) }
        func read(service: String, account: String) throws -> String? { nil }
        func write(service: String, account: String, value: String, label: String) throws { throw KeychainFailure(status: -34018) }
        func delete(service: String, account: String) throws {}
    }
    let helper = Helper(prefix: prefix, store: Failing(), parentIsTrusted: { true })
    let data = helper.answer(Data(#"{"op":"write","service":"\#(prefix).github","account":"a","value":"s3cret"}"#.utf8))
    let text = String(decoding: data, as: UTF8.self)
    #expect(text.contains("-34018"))
    #expect(!text.contains("s3cret"))
}

@Test func theBuildComesFromTheApplicationIdentifier() {
    #expect(build(of: "TEAM123.com.runnir.cli.dev")! == ("TEAM123.com.runnir.shared.dev", "com.runnir.app.dev"))
    #expect(build(of: "TEAM123.com.runnir.cli.local")! == ("TEAM123.com.runnir.shared.local", "com.runnir.app.local"))
    #expect(build(of: "TEAM123.com.runnir.cli")! == ("TEAM123.com.runnir.shared", "com.runnir.app"))
    #expect(build(of: "TEAM123.com.other") == nil)
    #expect(build(of: "nodot") == nil)
}
