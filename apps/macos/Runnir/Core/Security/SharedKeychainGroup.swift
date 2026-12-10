import Foundation
import Security

/// The Keychain group the app shares with the CLI's helper, RunnirKeychain
/// (ADR 0009): "<team>.com.runnir.shared", ".dev" and ".local" for those
/// builds. The team comes from the build's own application identifier,
/// which only a provisioning profile authorizes; a build without one shares
/// nothing.
enum SharedKeychainGroup {
    static let current: String? = {
        guard let task = SecTaskCreateFromSelf(nil) else { return nil }
        let application = SecTaskCopyValueForEntitlement(task, "com.apple.application-identifier" as CFString, nil) as? String
        return name(applicationIdentifier: application)
    }()

    static func name(applicationIdentifier: String?) -> String? {
        guard let application = applicationIdentifier, let dot = application.firstIndex(of: ".") else { return nil }
        let team = String(application[..<dot])
        switch application[application.index(after: dot)...] {
        case "com.runnir.app": return team + ".com.runnir.shared"
        case "com.runnir.app.dev": return team + ".com.runnir.shared.dev"
        case "com.runnir.app.local": return team + ".com.runnir.shared.local"
        default: return nil
        }
    }
}
