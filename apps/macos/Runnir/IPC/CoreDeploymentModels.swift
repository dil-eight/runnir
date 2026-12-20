import Foundation

/// A deployment's latest status, as GitHub names it; `unknown` when GitHub
/// has none.
enum CoreDeploymentState: Equatable, Sendable {
    case success, failure, error, inProgress, queued, pending, inactive, unknown
}

/// One deployment to an environment with its latest status.
struct CoreDeployment: Equatable, Identifiable, Sendable {
    let id: Int64
    let sha: String
    let ref: String
    /// Login of who created it; empty when GitHub has none.
    let creator: String
    let createdAt: Date?
    let state: CoreDeploymentState
    /// When the latest status was set.
    let stateAt: Date?
    let description: String
    /// The run the latest status links to on the repository's own server.
    let runID: Int64?
    /// The environment's address the latest status gives.
    let url: URL?
    /// The run's page on GitHub, when `runID` is set.
    let runURL: URL?
}

/// An environment with its latest deployment; nil when nothing was deployed.
struct CoreEnvironmentDeployment: Equatable, Identifiable, Sendable {
    let name: String
    let latest: CoreDeployment?
    var id: String { name }
}

/// The repository's environments (at most 30) with their latest deployments.
struct CoreDeployments: Equatable, Sendable, CoreGitHubAnswer {
    let access: CoreGitHubAccess
    let environments: [CoreEnvironmentDeployment]
    /// GitHub has more environments than those listed.
    let moreEnvironments: Bool
}

/// One page of an environment's deployments, newest first.
struct CoreDeploymentPage: Equatable, Sendable, CoreGitHubAnswer {
    let access: CoreGitHubAccess
    let deployments: [CoreDeployment]
    /// The page was full: the next one may hold more.
    let more: Bool
}
