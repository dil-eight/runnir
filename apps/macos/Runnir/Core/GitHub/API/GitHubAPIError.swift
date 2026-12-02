import Foundation

enum GitHubAPIError: Error, Equatable, LocalizedError, Sendable {
    case invalidRequest
    case missingCredentials
    case authenticationFailed
    case authorizationFailed
    case notFound
    case validationFailed(String?)
    case rateLimited(resetDate: Date?)
    case serverError(statusCode: Int)
    case invalidResponse
    case decodingFailed
    case networkUnavailable

    var errorDescription: String? {
        switch self {
        case .invalidRequest:
            String(localized: "The GitHub request could not be created.")
        case .missingCredentials:
            String(localized: "GitHub credentials are not available.")
        case .authenticationFailed:
            String(localized: "GitHub authentication failed. Sign in again.")
        case .authorizationFailed:
            String(localized: "GitHub denied access to this resource.")
        case .notFound:
            String(localized: "The GitHub resource was not found.")
        case .validationFailed(let message):
            message ?? String(localized: "GitHub rejected the request.")
        case .rateLimited:
            String(localized: "GitHub rate limit reached. Try again later.")
        case .serverError(let statusCode):
            String(localized: "GitHub returned server error \(statusCode).")
        case .invalidResponse:
            String(localized: "GitHub returned an invalid response.")
        case .decodingFailed:
            String(localized: "GitHub response could not be decoded.")
        case .networkUnavailable:
            String(localized: "Network connection is unavailable.")
        }
    }
}

struct GitHubErrorResponse: Decodable, Sendable {
    let message: String?
}
