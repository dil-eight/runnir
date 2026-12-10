import Foundation
import Security

// Spike for Task 1: `RunnirKeychain write NAME VALUE` / `RunnirKeychain read NAME` / `RunnirKeychain delete NAME`.
func applicationIdentifier() -> String? {
    guard let task = SecTaskCreateFromSelf(nil) else { return nil }
    return SecTaskCopyValueForEntitlement(task, "com.apple.application-identifier" as CFString, nil) as? String
}
guard let application = applicationIdentifier(), let dot = application.firstIndex(of: ".") else {
    FileHandle.standardError.write(Data("no application identifier\n".utf8)); exit(1)
}
let suffix = application.hasSuffix(".dev") ? ".dev" : application.hasSuffix(".local") ? ".local" : ""
let group = String(application[..<dot]) + ".com.runnir.shared" + suffix
let arguments = CommandLine.arguments
var query: [String: Any] = [kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: "com.runnir.spike",
                            kSecAttrAccount as String: arguments[2], kSecUseDataProtectionKeychain as String: true,
                            kSecAttrAccessGroup as String: group]
switch arguments[1] {
case "write":
    SecItemDelete(query as CFDictionary)
    query[kSecValueData as String] = Data(arguments[3].utf8)
    print(SecItemAdd(query as CFDictionary, nil))
case "delete":
    print(SecItemDelete(query as CFDictionary))
default:
    query[kSecReturnData as String] = true
    var item: CFTypeRef?
    let status = SecItemCopyMatching(query as CFDictionary, &item)
    print(status, (item as? Data).map { String(decoding: $0, as: UTF8.self) } ?? "-")
}
