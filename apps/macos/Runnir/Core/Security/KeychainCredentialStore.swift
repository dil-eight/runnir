import Foundation

actor KeychainCredentialStore: CredentialStoring {
    private let service: String
    private let account: String

    /// github.com's sign-in, as before Enterprise servers.
    static let defaultAccount = "oauth-token"

    init(service: String = KeychainCredentialStore.defaultService, account: String = KeychainCredentialStore.defaultAccount) {
        self.service = service
        self.account = account
    }

    /// The sign-in's Keychain item, or, for UI tests of a Debug build, an
    /// item of their own: a test run never reads the user's sign-in, and its
    /// Sign Out never removes it.
    static var defaultService: String {
        #if DEBUG
        if ProcessInfo.processInfo.arguments.contains("--ui-testing") { return "com.runnir.app.github.ui-testing" }
        #endif
        return service(for: .current)
    }

    /// The build's sign-in service: Runnir Dev keeps its own (B47).
    static func service(for build: RunnirBuild) -> String { "\(build.keychainPrefix).github" }

    /// A saved value that is not a credential (a plain token from an earlier
    /// development build) is dropped: the user signs in again.
    func credential() async throws -> StoredCredential? {
        guard let data = try GenericPassword.read(service: service, account: account) else { return nil }
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .secondsSince1970
        guard let credential = try? decoder.decode(StoredCredential.self, from: data) else {
            try GenericPassword.delete(service: service, account: account)
            return nil
        }
        return credential
    }

    func saveCredential(_ credential: StoredCredential) async throws {
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .secondsSince1970
        try GenericPassword.write(try encoder.encode(credential), service: service, account: account)
    }

    func removeToken() async throws {
        try GenericPassword.delete(service: service, account: account)
    }
}

enum KeychainError: Error, Equatable, Sendable {
    case invalidData
    case unhandledStatus(OSStatus)
}
