import Foundation

actor InMemoryCredentialStore: CredentialStoring {
    private var stored: StoredCredential?

    init(token: String? = nil) {
        self.stored = token.map { StoredCredential(accessToken: $0) }
    }

    init(credential: StoredCredential) {
        self.stored = credential
    }

    func credential() async throws -> StoredCredential? {
        stored
    }

    func saveCredential(_ credential: StoredCredential) async throws {
        stored = credential
    }

    func removeToken() async throws {
        stored = nil
    }
}
