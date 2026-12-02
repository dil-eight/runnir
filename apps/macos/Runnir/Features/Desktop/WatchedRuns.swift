import Foundation
import Observation

// MARK: Which repositories

/// The repositories the Runs tab watches (B39).
enum WatchedRepositories {
    /// The repositories of registered workspaces linked to GitHub, in the
    /// registry's order of their first workspace, each with all its
    /// workspaces, open ones first (a click opens the first); then the
    /// starred repositories in the order they were starred. A repository is
    /// listed once, whatever the case of its name.
    static func of(workspaces: [WorkspaceRecord], isOpen: (UUID) -> Bool, starred: [String]) -> [CoreWatchedRepository] {
        var out: [CoreWatchedRepository] = []
        var position: [String: Int] = [:]
        for workspace in workspaces {
            guard let key = workspace.githubRepository, let ref = GitHubRepositoryRef(key: key) else { continue }
            if let at = position[ref.key.lowercased()] {
                out[at].workspaceIDs.append(workspace.id)
            } else {
                position[ref.key.lowercased()] = out.count
                out.append(CoreWatchedRepository(repository: ref, workspaceIDs: [workspace.id]))
            }
        }
        for index in out.indices {
            let ids = out[index].workspaceIDs
            out[index].workspaceIDs = ids.filter(isOpen) + ids.filter { !isOpen($0) }
        }
        for key in starred {
            guard let ref = GitHubRepositoryRef(key: key), position[ref.key.lowercased()] == nil else { continue }
            position[ref.key.lowercased()] = out.count
            out.append(CoreWatchedRepository(repository: ref))
        }
        return out
    }
}

// MARK: Model

/// A failed or running run of a watched repository.
struct WatchedRun: Equatable, Identifiable, Sendable {
    let run: CoreWorkflowRun
    let repository: CoreWatchedRepository
    /// Its server, run and attempt: a re-run that fails again is a new row.
    var id: String { "\(repository.repository.serverID):\(run.id):\(run.runAttempt)" }
}

/// The tab the menu bar window and the Pull Requests window show, kept in
/// UserDefaults and shared by both.
enum MenuListTab: String, CaseIterable, Sendable {
    case pullRequests, runs

    static let defaultsKey = "menuListTab"

    /// The window's title.
    var title: String { self == .pullRequests ? "Pull Requests" : "Runs" }
    /// The control's label.
    var segment: String { self == .pullRequests ? String(localized: "Pull requests") : String(localized: "Runs") }
    var refreshHelp: String { self == .pullRequests ? String(localized: "Read pull requests again") : String(localized: "Read runs again") }
    var restoreHelp: String {
        self == .pullRequests ? String(localized: "Bring back the closed pull requests removed from this list") : String(localized: "Bring back the runs removed from this list")
    }
}

/// The signed-in user's failed and running runs in the watched
/// repositories, for the Runs tab and the menu bar icon (B39). Asked of the
/// Core every three minutes while signed in, when the menu or window opens
/// and when the watched repositories change.
@MainActor
@Observable
final class WatchedRunsModel: MenuList {
    private(set) var answers: [CoreWatchedRuns] = []
    /// Servers the Core reads nothing from until a time, by server id.
    private(set) var pauses: [String: Date] = [:]
    private(set) var loadedAt: Date?
    private(set) var isLoading = false
    /// The last ask got no answer: the Core is not ready or failed.
    private(set) var unanswered = false
    private(set) var dismissed: Dismissals
    @ObservationIgnored let poller = MenuListPoller()
    /// What the last answer was for; nil before any.
    @ObservationIgnored private var sent: [CoreWatchedRepository]?
    @ObservationIgnored var now: () -> Date = Date.init
    /// What to watch, read at every ask; the app delegate sets it.
    @ObservationIgnored var repositories: @MainActor () -> [CoreWatchedRepository] = { [] }

    init(store: FileDismissalStore?) {
        dismissed = Dismissals(store: store)
    }

    /// Until a first answer, an unready Core is asked again soon.
    var awaitingCore: Bool { unanswered }
    var isCurrent: Bool { !unanswered && !isOutdated }
    /// The watched repositories changed since the last answer.
    var isOutdated: Bool { sent.map { $0 != repositories() } ?? false }
    var updatedDetail: String { WatchedRunText.updated(count: watched.count) }

    /// The repositories read: the first 100.
    var watched: [CoreWatchedRuns] { answers.filter(\.watched) }
    /// Watched repositories whose Actions Runnir can't read.
    var skipped: [CoreWatchedRuns] { watched.filter { $0.access == .notVisible || $0.access == .permissionMissing } }
    /// Beyond the first 100: not read.
    var unwatched: [CoreWatchedRuns] { answers.filter { !$0.watched } }
    /// GitHub did not answer for some repositories; their runs are as read before.
    var offline: Bool { watched.contains { $0.access == .unavailable } }
    /// The oldest read of the runs listed; nil when none was read.
    var oldestRead: Date? { watched.compactMap(\.readAt).min() }
    /// When the latest pause of a server ends; nil when none is paused.
    var pausedUntil: Date? { pauses.values.filter { $0 > now() }.max() }
    /// What "Your runs in …" counts: the workspaces and the starred
    /// repositories whose runs were read.
    var scope: (workspaces: Int, starred: Int) {
        let read = watched.filter { $0.readAt != nil }.map(\.repository)
        return (read.reduce(0) { $0 + $1.workspaceIDs.count }, read.count { $0.workspaceIDs.isEmpty })
    }

    /// Failed runs not removed from the list, newest first.
    var failed: [WatchedRun] {
        rows(\.failed).filter { !dismissed.contains($0.id) }
            .sorted { ($0.run.updatedAt ?? .distantPast) > ($1.run.updatedAt ?? .distantPast) }
    }

    /// Running runs, newest first.
    var running: [WatchedRun] {
        rows(\.running).sorted { ($0.run.createdAt ?? .distantPast) > ($1.run.createdAt ?? .distantPast) }
    }

    /// The menu bar dot for the runs alone.
    var badge: MenuBarIcon.Badge { !failed.isEmpty ? .failed : running.isEmpty ? .none : .running }

    /// Each run once: a repository renamed on GitHub can be watched under
    /// both names, and GitHub answers both with the same runs.
    private func rows(_ list: KeyPath<CoreWatchedRuns, [CoreWorkflowRun]>) -> [WatchedRun] {
        var seen: Set<String> = []
        return watched.flatMap { answer in answer[keyPath: list].map { WatchedRun(run: $0, repository: answer.repository) } }
            .filter { seen.insert($0.id).inserted }
    }

    /// Asks the Core; `force` reads every repository on GitHub again.
    func refresh(hub: CoreHub, force: Bool = false) async {
        guard !isLoading else { return }
        isLoading = true
        defer { isLoading = false }
        let asked = repositories()
        guard !asked.isEmpty else {
            answers = []
            pauses = [:]
            unanswered = false
            sent = asked
            loadedAt = now()
            return
        }
        guard let result = await hub.watchedRuns(asked, refresh: force) else {
            unanswered = true
            return // keep what was read
        }
        answers = result.repositories
        pauses = result.pauses
        unanswered = false
        sent = asked
        loadedAt = now()
    }

    /// Removes a failed run's attempt from the list, on this Mac.
    func dismiss(_ run: WatchedRun) {
        dismissed.add(run.id, at: now())
    }

    func restoreDismissed() {
        dismissed.removeAll()
    }

    func clear() {
        guard loadedAt != nil || !answers.isEmpty || sent != nil else { return }
        answers = []
        pauses = [:]
        loadedAt = nil
        unanswered = false
        sent = nil
    }
}

// MARK: Text

/// The words of the Runs tab, kept apart from the views to be tested.
enum WatchedRunText {
    /// "Workflow · title"; the title alone when it is the workflow's name.
    static func title(_ run: CoreWorkflowRun) -> String {
        run.displayTitle.isEmpty || run.displayTitle == run.name ? run.name : "\(run.name) · \(run.displayTitle)"
    }

    /// "host · owner/name · branch · failed 4 minutes ago", the host only when given.
    static func subtitle(_ row: WatchedRun, host: String?, now: Date) -> String {
        var parts = [row.repository.repository.fullName, row.run.branch, when(row.run, now: now)].filter { !$0.isEmpty }
        if let host { parts.insert(host, at: 0) }
        return parts.joined(separator: " · ")
    }

    /// What the run did and how long ago.
    static func when(_ run: CoreWorkflowRun, now: Date) -> String {
        let at: Date?
        let word: String
        switch (run.status, run.conclusion) {
        case ("completed", "timed_out"): (word, at) = ("timed out", run.updatedAt)
        case ("completed", _): (word, at) = ("failed", run.updatedAt)
        case ("in_progress", _): (word, at) = ("started", run.createdAt)
        case ("waiting", _): (word, at) = ("waiting", run.createdAt)
        default: (word, at) = ("queued", run.createdAt)
        }
        guard let at else { return word }
        return word + " " + ActivityFreshnessText.relative(at, now)
    }

    /// What a click does: its workspace's window, or GitHub.
    static func action(_ row: WatchedRun, workspaceName: (UUID) -> String?) -> String {
        if let id = row.repository.workspaceIDs.first, let name = workspaceName(id) { return "Open in \(name)" }
        return "Open on GitHub"
    }

    /// After "Updated …": the number of repositories watched.
    static func updated(count: Int) -> String {
        " · \(count) " + (count == 1 ? "repository" : "repositories")
    }

    static func skipped(_ count: Int) -> String {
        count == 1
            ? "1 repository skipped: Runnir can't read its Actions."
            : "\(count) repositories skipped: Runnir can't read their Actions."
    }

    static func budget(watched: Int, total: Int) -> String {
        String(localized: "Watching \(watched) of \(total) repositories: workspaces first, then starred ones in the order you starred them.")
    }

    /// Under "No failed or running runs"; nil when nothing was read.
    static func scope(workspaces: Int, starred: Int) -> String? {
        var parts: [String] = []
        if workspaces > 0 { parts.append("\(workspaces) " + (workspaces == 1 ? "workspace" : "workspaces")) }
        if starred > 0 { parts.append("\(starred) starred " + (starred == 1 ? "repository" : "repositories")) }
        return parts.isEmpty ? nil : String(localized: "Your runs in ") + parts.joined(separator: String(localized: " and ")) + "."
    }

    /// The Core did not answer the last ask.
    static func unanswered(readAt: Date?) -> String {
        String(localized: "Runnir Core isn't answering, so your runs can't be read.") + read(at: readAt)
    }

    static func paused(until: Date, readAt: Date?) -> String {
        String(localized: "Paused until \(time(until)) to keep the GitHub rate limit.") + read(at: readAt)
    }

    static func offline(readAt: Date?) -> String {
        String(localized: "GitHub can't be reached.") + read(at: readAt)
    }

    /// When the runs shown were read; nothing when none was.
    private static func read(at date: Date?) -> String {
        date.map { " These runs were read at \(time($0))." } ?? ""
    }

    private static func time(_ date: Date) -> String { date.formatted(date: .omitted, time: .shortened) }
}
