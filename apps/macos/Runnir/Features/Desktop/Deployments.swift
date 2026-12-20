import Foundation
import Observation

/// Words and icons of a deployment.
enum DeploymentText {
    /// The run icon a deployment's state is drawn with.
    static func outcome(_ state: CoreDeploymentState) -> CoreRunOutcome {
        switch state {
        case .success: .succeeded
        case .failure, .error: .failed
        case .inProgress: .running
        case .queued, .pending: .queued
        case .inactive, .unknown: .neutral
        }
    }

    static func label(_ state: CoreDeploymentState) -> String {
        switch state {
        case .success: "Deployed"
        case .failure: "Failed"
        case .error: "Error"
        case .inProgress: "Deploying"
        case .queued: "Queued"
        case .pending: "Pending"
        case .inactive: "Inactive"
        case .unknown: "No status"
        }
    }

    /// "abc1234 · main": the short commit and the ref.
    static func commit(_ deployment: CoreDeployment) -> String {
        [String(deployment.sha.prefix(7)), deployment.ref].filter { !$0.isEmpty }.joined(separator: " · ")
    }
}

/// Where Open Run goes: Runnir's inspector for a run among the workspace's
/// saved runs, otherwise the run's page on GitHub.
enum DeploymentRunLink: Equatable {
    case inspector(Int64)
    case github(URL)

    static func resolve(_ deployment: CoreDeployment, savedRunIDs: Set<Int64>) -> DeploymentRunLink? {
        guard let id = deployment.runID else { return nil }
        if savedRunIDs.contains(id) { return .inspector(id) }
        return deployment.runURL.map(DeploymentRunLink.github)
    }
}

/// What the Deployments section shows: the environments with their latest
/// deployments, and one environment's history, read page by page. It reads
/// only when asked; the Core keeps answers a minute.
@MainActor @Observable
final class DeploymentsModel {
    enum Phase: Equatable {
        case loading
        case loaded
        case failed(CoreGitHubAccess)
    }

    private(set) var phase: Phase = .loading
    private(set) var environments: [CoreEnvironmentDeployment] = []
    private(set) var moreEnvironments = false
    /// The environment whose history is open; nil shows the environments.
    private(set) var selected: String?
    private(set) var history: [CoreDeployment] = []
    private(set) var historyPhase: Phase = .loaded
    private(set) var moreHistory = false
    @ObservationIgnored private var nextPage = 1
    /// Counts openings and closings of a history: an answer read for an
    /// earlier one is dropped, even for an environment of the same name.
    @ObservationIgnored private var opening = 0
    @ObservationIgnored private let read: () async -> CoreDeployments
    @ObservationIgnored private let readPage: (String, Int) async -> CoreDeploymentPage

    init(read: @escaping () async -> CoreDeployments, readPage: @escaping (String, Int) async -> CoreDeploymentPage) {
        self.read = read
        self.readPage = readPage
    }

    /// Reads the environments; what is shown stays while it reads.
    func load() async {
        if environments.isEmpty { phase = .loading }
        let answer = await read()
        guard answer.access == .ok else {
            phase = .failed(answer.access)
            return
        }
        environments = answer.environments
        moreEnvironments = answer.moreEnvironments
        phase = .loaded
    }

    /// Reads again what is shown, after the GitHub sign-in changed: the
    /// environments and, when one is open, its history from the first page.
    func reload() async {
        await load()
        if let environment = selected { await open(environment) }
    }

    /// Opens an environment's history at its first page.
    func open(_ environment: String) async {
        opening += 1
        selected = environment
        history = []
        moreHistory = false
        nextPage = 1
        await loadMore()
    }

    func close() {
        opening += 1
        selected = nil
        history = []
        moreHistory = false
        historyPhase = .loaded
        nextPage = 1
    }

    /// Reads the next page of the open history; a failed page is read again
    /// by the next call.
    func loadMore() async {
        guard let environment = selected else { return }
        let asked = opening
        historyPhase = .loading
        let page = await readPage(environment, nextPage)
        guard opening == asked else { return }
        guard page.access == .ok else {
            historyPhase = .failed(page.access)
            return
        }
        history += page.deployments
        moreHistory = page.more && !page.deployments.isEmpty
        nextPage += 1
        historyPhase = .loaded
    }
}
