import Foundation
import Security

/// The program's own application identifier, from its signature.
public func ownApplicationIdentifier() -> String? {
    guard let task = SecTaskCreateFromSelf(nil) else { return nil }
    return SecTaskCopyValueForEntitlement(task, "com.apple.application-identifier" as CFString, nil) as? String
}

/// The shared group and the services' prefix of this build, from its
/// application identifier: "<team>.com.runnir.cli.dev" gives
/// "<team>.com.runnir.shared.dev" and "com.runnir.app.dev".
public func build(of application: String) -> (group: String, prefix: String)? {
    guard let dot = application.firstIndex(of: ".") else { return nil }
    let team = String(application[..<dot])
    let bundle = application[application.index(after: dot)...]
    for (identifier, suffix) in [("com.runnir.cli", ""), ("com.runnir.cli.local", ".local"), ("com.runnir.cli.dev", ".dev")]
        where bundle == identifier {
        return (team + ".com.runnir.shared" + suffix, "com.runnir.app" + suffix)
    }
    return nil
}

/// The parent process is signed, validly, by this program's team. A parent
/// that went away (pid 1) or changed during the check is not trusted.
public func parentIsOfTeam(_ team: String) -> Bool {
    let parent = getppid()
    guard parent > 1 else { return false }
    var code: SecCode?
    let attributes = [kSecGuestAttributePid: parent] as CFDictionary
    guard SecCodeCopyGuestWithAttributes(nil, attributes, [], &code) == errSecSuccess, let code else { return false }
    var requirement: SecRequirement?
    let text = "anchor apple generic and certificate leaf[subject.OU] = \"\(team)\""
    guard SecRequirementCreateWithString(text as CFString, [], &requirement) == errSecSuccess, let requirement else { return false }
    let valid = SecCodeCheckValidity(code, [], requirement) == errSecSuccess
    return valid && getppid() == parent
}
