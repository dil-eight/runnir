import Foundation

/// Reads the token from the backing store once and serves it from memory, so
/// the Keychain is consulted once per launch instead of on every API request.
/// A failed read is not cached: after the user denies a Keychain prompt, the
/// next request asks again. Writes go to the backing store first.
actor CachingCredentialStore: CredentialStoring {
    private let backing: any CredentialStoring
    /// `.none`: not loaded yet. `.some(nil)`: loaded, no token.
    private var cached: StoredCredential??

    init(wrapping backing: any CredentialStoring) {
        self.backing = backing
    }

    /// The app's single Keychain-backed store.
    static let keychain = CachingCredentialStore(wrapping: KeychainCredentialStore())

    func credential() async throws -> StoredCredential? {
        if let cached { return cached }
        let loaded = try await backing.credential()
        cached = .some(loaded)
        return loaded
    }

    func saveCredential(_ credential: StoredCredential) async throws {
        try await backing.saveCredential(credential)
        cached = .some(credential)
    }

    func removeToken() async throws {
        try await backing.removeToken()
        cached = .some(nil)
    }
}
