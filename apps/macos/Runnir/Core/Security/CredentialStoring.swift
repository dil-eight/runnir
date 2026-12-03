import Foundation

/// What is kept in the Keychain for one sign-in: the token the API accepts
/// and, for a token from the Device Flow, what is needed to renew it. A
/// pasted token has neither a refresh token nor an expiry.
struct StoredCredential: Codable, Equatable, Sendable {
    var accessToken: String
    var refreshToken: String?
    /// When `accessToken` stops working; nil when it never does.
    var expiresAt: Date?
    /// When `refreshToken` stops working; nil when unknown or never.
    var refreshExpiresAt: Date?

    init(accessToken: String, refreshToken: String? = nil, expiresAt: Date? = nil, refreshExpiresAt: Date? = nil) {
        self.accessToken = accessToken
        self.refreshToken = refreshToken
        self.expiresAt = expiresAt
        self.refreshExpiresAt = refreshExpiresAt
    }
}

protocol CredentialStoring: Sendable {
    func credential() async throws -> StoredCredential?
    /// Replaces the access token and the refresh token together: renewing
    /// rotates both, so a store that kept only one would lose the sign-in.
    func saveCredential(_ credential: StoredCredential) async throws
    func removeToken() async throws
}

extension CredentialStoring {
    func token() async throws -> String? {
        try await credential()?.accessToken
    }

    func saveToken(_ token: String) async throws {
        try await saveCredential(StoredCredential(accessToken: token))
    }
}
