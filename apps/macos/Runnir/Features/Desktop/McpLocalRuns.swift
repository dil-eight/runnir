import Foundation
import Observation

/// An MCP client's run of macOS jobs without the sandbox, shown over the
/// workspace window until the user runs or cancels it, or it expires. The
/// Core plans and starts the run (core/internal/localstart); the app only
/// asks this question for it.
@MainActor
@Observable
final class McpUnsandboxedPrompt: Identifiable {
    let id = UUID()
    /// The MCP request it answers.
    let requestID: String
    let client: String
    let workspace: WorkspaceRecord
    let windowID: UUID
    /// "CI › build-ios".
    let jobs: [String]
    /// Why it did not run, once decided.
    private(set) var outcome: String?
    @ObservationIgnored private var decided: Bool?
    @ObservationIgnored private var continuation: CheckedContinuation<Bool, Never>?

    init(requestID: String, client: String, workspace: WorkspaceRecord, windowID: UUID, jobs: [String]) {
        self.requestID = requestID
        self.client = McpClientName.display(client)
        self.workspace = workspace
        self.windowID = windowID
        self.jobs = jobs
    }

    func run() { finish(true, nil) }

    func cancel() { finish(false, "Cancelled in Runnir; nothing ran.") }

    func expire() { finish(false, "Nobody answered in Runnir within 5 minutes; nothing ran.") }

    /// The client no longer waits: the question comes down.
    func withdraw() { finish(false, Self.gone) }

    static let gone = "The call stopped waiting before the run could start; nothing ran."

    /// Waits for Run, Cancel or the end of the prompt's life.
    func decision() async -> Bool {
        if let decided { return decided }
        return await withCheckedContinuation { continuation = $0 }
    }

    private func finish(_ run: Bool, _ outcome: String?) {
        guard decided == nil else { return }
        decided = run
        self.outcome = outcome
        continuation?.resume(returning: run)
        continuation = nil
    }
}
