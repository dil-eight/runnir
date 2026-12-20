import Foundation

/// What the Core could do with GitHub for a repository.
enum CoreGitHubAccess: Equatable, Sendable {
    case ok
    /// The working tree has no origin on github.com.
    case noRemote
    case signedOut
    /// GitHub refused the token; the Core forgot it.
    case tokenRejected
    /// The Runnir Desktop app is not installed on the repository, or the user cannot see it.
    case notVisible
    /// The app is installed, but it or the user lacks a permission for this:
    /// the installation has not accepted new permissions, or the user cannot
    /// write to the repository.
    case permissionMissing
    case rateLimited(until: Date?)
    case unavailable
}

/// A GitHub answer: the access outcome and the items when it was `.ok`.
struct CoreGitHubResult<Item: Sendable>: Sendable {
    let access: CoreGitHubAccess
    let items: [Item]
    /// Another CI the repository's root files show; only a list of workflows
    /// that came back empty says.
    var otherCI: CoreOtherCI? = nil
}

extension CoreGitHubResult: Equatable where Item: Equatable {}

/// The GitHub repository a working tree is linked to, as the Core reads it.
struct CoreGitHubRepository: Equatable, Sendable {
    let access: CoreGitHubAccess
    let fullName: String
    /// "public", "private" or "internal".
    let visibility: String
    let defaultBranch: String
    let htmlURL: URL?
    /// The signed-in user can push, so can start, cancel and re-run workflows.
    var canPush = false
    /// The installation of the repository's owner, when the user can see it.
    var installation: CoreGitHubInstallation? = nil

    static func failed(_ access: CoreGitHubAccess) -> CoreGitHubRepository {
        CoreGitHubRepository(access: access, fullName: "", visibility: "", defaultBranch: "", htmlURL: nil)
    }
}

/// The GitHub Actions runs on a pull request's head commit, summed up.
enum CorePullRequestCI: Equatable, Sendable {
    /// No workflow ran on the head commit.
    case none
    case running
    case passed
    case failed
    case cancelled
    /// The head could not be read (the token lacks Pull requests read).
    case unknown
}

/// A GitHub server as the Core knows it: github.com (empty id) or an
/// Enterprise server the user added.
struct GitHubServerRef: Hashable, Sendable, Codable {
    /// Empty for github.com; a lowercase UUID for an Enterprise server.
    let id: String
    /// The REST API root; nil for github.com.
    let apiURL: URL?
    /// The web URL's host, lowercased, without port.
    let webHost: String
    /// The web URL, for links such as token settings; not sent to the Core.
    var webURL: URL? = nil

    static let dotCom = GitHubServerRef(id: "", apiURL: nil, webHost: "github.com", webURL: URL(string: "https://github.com"))
    var isDotCom: Bool { id.isEmpty }
}

/// A repository on one server.
struct GitHubRepositoryRef: Hashable, Sendable, Codable {
    /// Empty for github.com.
    let serverID: String
    /// "owner/name".
    let fullName: String

    /// What lists and files store: "owner/name" on github.com, as before
    /// Enterprise servers, and "<server id>:owner/name" elsewhere.
    var key: String { serverID.isEmpty ? fullName : serverID + ":" + fullName }

    init(serverID: String, fullName: String) {
        self.serverID = serverID
        self.fullName = fullName
    }

    /// Reads a `key`; nil when the name or the server id is malformed.
    init?(key: String) {
        let parts = key.split(separator: ":", maxSplits: 1).map(String.init)
        let (server, name) = parts.count == 2 ? (parts[0], parts[1]) : ("", key)
        if !server.isEmpty {
            guard let uuid = UUID(uuidString: server), uuid.uuidString.lowercased() == server else { return nil }
        }
        guard GitHubRepositoryName.isValid(name) else { return nil }
        self.init(serverID: server, fullName: name)
    }
}

/// A repository the Runs tab watches for the user's runs (B39).
struct CoreWatchedRepository: Equatable, Hashable, Sendable {
    let repository: GitHubRepositoryRef
    /// The registered workspaces linked to it, the one a click opens
    /// first; empty for a starred repository without one.
    var workspaceIDs: [UUID] = []
}

/// One watched repository's failed and running runs, as the Core read them.
struct CoreWatchedRuns: Equatable, Sendable {
    let repository: CoreWatchedRepository
    let access: CoreGitHubAccess
    /// False beyond the first 100: nothing was read.
    let watched: Bool
    let failed: [CoreWorkflowRun]
    let running: [CoreWorkflowRun]
    /// When the runs were read; nil for never.
    let readAt: Date?
}

struct CoreWatchedRunsList: Equatable, Sendable {
    let repositories: [CoreWatchedRuns]
    /// Servers the Core reads no further until a time, by server id.
    let pauses: [String: Date]
}

/// One of the signed-in user's pull requests.
struct CorePullRequest: Equatable, Identifiable, Sendable {
    /// Its link; without one, its server, repository and number.
    var id: String { htmlURL?.absoluteString ?? "\(server):\(repository)#\(number)" }
    let repository: String
    let number: Int64
    let title: String
    let htmlURL: URL?
    /// "open", "closed" or "merged".
    let state: String
    let draft: Bool
    let headBranch: String
    let updatedAt: Date?
    let closedAt: Date?
    let ci: CorePullRequestCI
    let ciRuns: Int
    let ciFailed: Int
    let ciRunning: Int
    /// The run to look at: the first failed one, else the first running one.
    let ciURL: URL?
    /// The server it is on; empty is github.com. Set by the hub.
    var server: String = ""
}

/// The user's open pull requests and those closed recently.
struct CorePullRequests: Equatable, Sendable {
    let access: CoreGitHubAccess
    let open: [CorePullRequest]
    let closed: [CorePullRequest]
    /// Some open pull request's head could not be read; its CI is unknown.
    let headsUnreadable: Bool
    /// Runnir Desktop installations, suspended or without Pull requests
    /// read, whose private repositories' pull requests the search misses.
    var pendingInstallations: [CoreGitHubInstallation] = []

    static func failed(_ access: CoreGitHubAccess) -> CorePullRequests {
        CorePullRequests(access: access, open: [], closed: [], headsUnreadable: false)
    }
}

/// What issued the token Runnir uses, as the Core tells it.
enum CoreGitHubCredentialKind: Equatable, Sendable {
    /// Signing in to the Runnir Desktop app: reaches its installations.
    case appUser
    /// Personal access token (classic): scopes.
    case classic
    /// Fine-grained personal access token: chosen repositories and permissions.
    case fineGrained
    case oauth
    case other

    /// A personal token (or another that is not the app's): its rights are
    /// set on the token, not by installing the app.
    var isPersonal: Bool { self != .appUser }
}

/// A right a token needs, one line of the checklist: a fine-grained
/// permission or a classic scope. The Core owns the list.
struct CoreGitHubRequirement: Equatable, Sendable, Identifiable {
    enum Access: Equatable, Sendable { case none, read, write }

    /// GitHub's name for it: "actions", or the scope "repo".
    let key: String
    /// As GitHub's token form names it.
    let title: String
    let access: Access
    /// The Core's English wording; the app translates by `key`.
    let why: String
    let breaks: String
    var id: String { key }

    /// The level as GitHub's form words it; empty for a scope.
    var accessTitle: String {
        switch access {
        case .none: ""
        case .read: "Read-only"
        case .write: "Read and write"
        }
    }
}

/// How to create a token Runnir can use: the form to open and the rights to
/// tick in it.
struct CoreGitHubTokenSetup: Equatable, Sendable {
    enum Reason: Equatable, Sendable {
        case none
        /// An Enterprise server older than 3.21: no pre-filled fine-grained form.
        case serverTooOld
        /// The server did not tell its version.
        case versionUnknown
    }

    /// `.fineGrained` or `.classic`.
    let kind: CoreGitHubCredentialKind
    let url: URL
    let requirements: [CoreGitHubRequirement]
    let reason: Reason
}

/// What a token can do, before Runnir uses it.
struct CoreGitHubTokenCheck: Equatable, Sendable {
    enum State: Equatable, Sendable { case passed, missing, unknown }

    struct Item: Equatable, Sendable, Identifiable {
        var id: String { name }
        let name: String
        let state: State
        let detail: String
        /// Set when the row is one of the rights in the setup checklist.
        var requirement: CoreGitHubRequirement? = nil
    }

    let access: CoreGitHubAccess
    let kind: CoreGitHubCredentialKind
    let login: String
    let scopes: [String]
    let expiresAt: Date?
    let repositories: Int
    let checks: [Item]
    /// Nothing Runnir needs is missing; unknown checks do not count.
    let suitable: Bool

    static func failed(_ access: CoreGitHubAccess, kind: CoreGitHubCredentialKind = .other) -> CoreGitHubTokenCheck {
        CoreGitHubTokenCheck(access: access, kind: kind, login: "", scopes: [], expiresAt: nil, repositories: 0, checks: [], suitable: false)
    }
}

/// An account where the Runnir Desktop app is installed.
struct CoreGitHubInstallation: Equatable, Identifiable, Sendable {
    let id: Int64
    let account: String
    /// "User" or "Organization".
    let accountType: String
    /// "all" or "selected".
    let repositorySelection: String
    /// Where the account's owner changes which repositories the app reaches
    /// and accepts new permissions.
    let htmlURL: URL?
    /// Permissions Runnir needs that the installation has not granted, such
    /// as "actions: write".
    var missingPermissions: [String] = []
    var suspended = false
}

/// A github.com repository the signed-in user's token reaches.
struct CoreGitHubAccountRepository: Equatable, Identifiable, Sendable {
    /// Its `GitHubRepositoryRef.key`: "owner/name" on github.com, unique
    /// across servers.
    var id: String { ref.key }
    /// "owner/name" as GitHub spells it.
    let fullName: String
    let owner: String
    let name: String
    let description: String
    /// "public", "private" or "internal".
    let visibility: String
    let defaultBranch: String
    let htmlURL: URL?
    let pushedAt: Date?
    let archived: Bool
    let fork: Bool
    /// The user can push, so can start workflows.
    let canPush: Bool
    let installationID: Int64
    /// The server it is on; empty is github.com. Set by the list's model.
    var server: String = ""

    var ref: GitHubRepositoryRef { GitHubRepositoryRef(serverID: server, fullName: fullName) }
}

/// The repositories of the accounts where the app is installed.
struct CoreGitHubAccount: Equatable, Sendable {
    let access: CoreGitHubAccess
    let installations: [CoreGitHubInstallation]
    /// Newest push first.
    let repositories: [CoreGitHubAccountRepository]
    /// More repositories exist than the Core read.
    let truncated: Bool
    /// A personal token lists what it reaches and has no installations.
    var credentialKind: CoreGitHubCredentialKind = .appUser

    static func failed(_ access: CoreGitHubAccess) -> CoreGitHubAccount {
        CoreGitHubAccount(access: access, installations: [], repositories: [], truncated: false)
    }
}

struct CoreGitHubWorkflow: Equatable, Identifiable, Sendable {
    let id: Int64
    let name: String
    let path: String
    let state: String
    let htmlURL: URL?

    /// A workflow file that can be started by hand when it has a
    /// workflow_dispatch trigger. Workflows GitHub runs itself (Dependabot,
    /// code scanning: "dynamic/...") cannot be.
    var canBeStartedByHand: Bool { state == "active" && path.hasPrefix(".github/workflows/") }
}

/// GitHub's run status and conclusion, kept as strings from the API and
/// interpreted by `CoreRunOutcome`.
/// What a run belongs to, as the Core linked it.
enum CoreRunLink: Equatable, Sendable {
    case none
    /// Ran on a commit of the pull request, before its merge.
    case pullRequest(Int64)
    /// Ran on the commit the pull request's merge created.
    case afterMerge(Int64)

    var pullRequest: Int64? {
        switch self {
        case .none: nil
        case .pullRequest(let number), .afterMerge(let number): number
        }
    }
}

/// The six statuses runs are searched and filtered by, as the Core assigns them.
enum CoreRunStatusGroup: Equatable, Sendable {
    case succeeded, failed, cancelled, running, queued, skipped
}

/// An attempt of a run that Runnir started on this Mac (B46): a dispatch
/// starts attempt 1, a re-run the next attempt. GitHub keeps no mark of it.
struct CoreRunnirStart: Equatable, Sendable {
    enum Kind: Equatable, Sendable { case dispatch, rerun, rerunFailed, rerunJob }

    let attempt: Int64
    let kind: Kind
    let sentAt: Date
}

struct CoreWorkflowRun: Equatable, Identifiable, Sendable {
    let id: Int64
    let workflowID: Int64
    let name: String
    let displayTitle: String
    let runNumber: Int64
    let event: String
    let status: String
    let conclusion: String?
    let branch: String
    let headSHA: String
    let actor: String?
    let htmlURL: URL?
    let createdAt: Date?
    let updatedAt: Date?
    /// 1 for the first attempt; each re-run adds one.
    var runAttempt: Int64 = 1
    /// "owner/name" the head commit came from; a fork's differs.
    var headRepository = ""
    /// The first line of the head commit's message.
    var commitTitle = ""
    var link: CoreRunLink = .none
    /// The newest run of the same workflow on a newer commit of the pull
    /// request; nil when this run is not superseded.
    var supersededBy: Int64?
    /// Which of the six statuses the Core counts the run as; nil when it did
    /// not say. The app does not work it out from status and conclusion.
    var statusGroup: CoreRunStatusGroup?
    /// The attempts Runnir started on this Mac, oldest first, up to
    /// `runAttempt`; only this Mac knows them.
    var runnirStarts: [CoreRunnirStart] = []

    var isSuperseded: Bool { supersededBy != nil }
    /// Superseded and still going: it uses runners for a commit the pull
    /// request has moved past.
    var isOutdated: Bool { isSuperseded && outcome.isActive }
    /// Runnir started an attempt of this run on this Mac.
    var startedFromRunnir: Bool { !runnirStarts.isEmpty }

    var outcome: CoreRunOutcome { CoreRunOutcome(status: status, conclusion: conclusion) }
    var title: String { displayTitle.isEmpty ? name : displayTitle }
    /// GitHub re-runs failed jobs only for a run that ended with failed or
    /// cancelled jobs; a startup failure has no jobs to re-run.
    var canRerunFailedJobs: Bool {
        status == "completed" && ["failure", "cancelled", "timed_out"].contains(conclusion ?? "")
    }
}

struct CoreRunStep: Equatable, Identifiable, Sendable {
    let number: Int64
    let name: String
    let status: String
    let conclusion: String?
    var startedAt: Date? = nil
    var completedAt: Date? = nil
    var id: Int64 { number }
    var outcome: CoreRunOutcome { CoreRunOutcome(status: status, conclusion: conclusion) }
}

struct CoreRunJob: Equatable, Identifiable, Sendable {
    let id: Int64
    let name: String
    let status: String
    let conclusion: String?
    let startedAt: Date?
    let completedAt: Date?
    let htmlURL: URL?
    let steps: [CoreRunStep]
    /// The id of the job of the run's workflow file it belongs to, as the
    /// Core matched their names; empty when none claims it.
    var workflowJobID = ""
    var outcome: CoreRunOutcome { CoreRunOutcome(status: status, conclusion: conclusion) }
}

/// The jobs of the workflow file a run used, read at the run's commit, with
/// their needs: what the run's graph is drawn from.
/// Why a job of a run did not run, as the Core read it from the file at the
/// run's commit, the run and its jobs (B35).
struct CoreJobSkip: Equatable, Sendable {
    enum Kind: Equatable, Sendable { case needs, conditionFalse, notKnown, notInRun }

    struct Value: Equatable, Sendable {
        let name: String
        let value: String
    }

    let jobID: String
    let kind: Kind
    /// For `.needs`: the job it needs that did not succeed, and its result
    /// ("failure", "cancelled" or "skipped").
    let need: String
    let needResult: String
    let condition: String
    /// What the condition read of the run, in the order it read it.
    let values: [Value]
    /// What the condition reads that Runnir does not know.
    let unknown: [String]
    let note: String
}

/// Why a run, or a job of it, has not started, as the Core read it from the
/// file at the run's commit, the active runs, GitHub and, when turned on,
/// githubstatus.com (B36).
enum CoreWaitKind: Equatable, Sendable { case concurrency, approval, selfHosted, notKnown, incident }

/// The run that holds a concurrency group.
struct CoreWaitHolder: Equatable, Sendable {
    let runID: Int64
    let runNumber: Int64
    let workflow: String
    let branch: String
}

/// An environment a job waits for, and who may approve it.
struct CoreWaitEnvironment: Equatable, Sendable {
    let name: String
    /// The signed-in user may approve it.
    let canApprove: Bool
    let reviewers: [String]
}

/// A wait of the whole run (empty `jobID`) or of one job of the file.
struct CoreRunWait: Equatable, Sendable {
    var jobID = ""
    let kind: CoreWaitKind
    /// The concurrency group as the run makes it; as written when it reads
    /// what Runnir does not know, named in `unknown`.
    var group = ""
    var holder: CoreWaitHolder?
    var unknown: [String] = []
    var environments: [CoreWaitEnvironment] = []
    /// The job's runs-on as written.
    var labels: [String] = []
    var queuedSince: Date?
    var incidentTitle = ""
    var incidentURL: URL?
    var note = ""
}

struct CoreRunWorkflow: Equatable, Sendable {
    let access: CoreGitHubAccess
    let path: String
    let jobs: [CoreJob]
    /// Why there are no jobs; empty when the file was read and parsed.
    let problem: String
    /// Why each skipped job was skipped, and the jobs a finished run has no job for.
    var skips: [CoreJobSkip] = []
    /// Which file GitHub ran when it is not the one read; empty when it is.
    var sourceNote = ""
    /// Why the run has not started, for the line above its graph (B36).
    var runWait: CoreRunWait?
    /// Why each job of the file that waits has not started.
    var waits: [CoreRunWait] = []

    func skip(for jobID: String) -> CoreJobSkip? { skips.first { $0.jobID == jobID } }

    func wait(for jobID: String) -> CoreRunWait? { waits.first { $0.jobID == jobID } }

    static func failed(_ access: CoreGitHubAccess) -> CoreRunWorkflow {
        CoreRunWorkflow(access: access, path: "", jobs: [], problem: "")
    }
}

/// The one thing a person wants to know about a run, job or step.
enum CoreRunOutcome: Equatable, Sendable {
    case queued
    case running
    case succeeded
    case failed
    case cancelled
    case skipped
    case neutral

    init(status: String, conclusion: String?) {
        switch (status, conclusion ?? "") {
        case ("completed", "success"): self = .succeeded
        case ("completed", "failure"), ("completed", "timed_out"), ("completed", "startup_failure"): self = .failed
        case ("completed", "cancelled"): self = .cancelled
        case ("completed", "skipped"): self = .skipped
        case ("completed", _): self = .neutral
        case ("in_progress", _): self = .running
        default: self = .queued // queued, waiting, requested, pending
        }
    }

    /// Still going: worth checking again soon.
    var isActive: Bool { self == .queued || self == .running }

    var label: String {
        switch self {
        case .queued: "Queued"
        case .running: "In progress"
        case .succeeded: "Succeeded"
        case .failed: "Failed"
        case .cancelled: "Cancelled"
        case .skipped: "Skipped"
        case .neutral: "Completed"
        }
    }

    var symbol: String {
        switch self {
        case .queued: "clock"
        case .running: "arrow.triangle.2.circlepath"
        case .succeeded: "checkmark.circle.fill"
        case .failed: "xmark.circle.fill"
        case .cancelled: "stop.circle"
        case .skipped: "arrow.uturn.right.circle"
        case .neutral: "minus.circle"
        }
    }
}

// MARK: Dispatch

struct CoreGitHubRefs: Equatable, Sendable {
    let access: CoreGitHubAccess
    let defaultBranch: String
    let branches: [String]
    let tags: [String]
}

enum CoreDispatchInputKind: Equatable, Sendable {
    case string, boolean, choice, number, environment
}

struct CoreDispatchInput: Equatable, Identifiable, Sendable {
    let name: String
    let description: String
    let kind: CoreDispatchInputKind
    let required: Bool
    let defaultValue: String
    let options: [String]
    var id: String { name }
}

/// Whether a workflow can be started by hand at a ref, from the file GitHub
/// will run.
struct CoreDispatchDefinition: Equatable, Sendable {
    let access: CoreGitHubAccess
    let dispatchable: Bool
    let inputs: [CoreDispatchInput]
    let parseError: String?
}

/// A validated dispatch waiting for the user's confirmation, or the reasons it
/// cannot run.
struct CorePreparedDispatch: Equatable, Sendable {
    let access: CoreGitHubAccess
    let dispatchID: String?
    let expiresAt: Date?
    let problems: [String]
    let workflowPath: String
}

struct CoreDispatchResult: Equatable, Sendable {
    let access: CoreGitHubAccess
    /// Set when GitHub accepted the request.
    let dispatchedAt: Date?
    /// The new run when GitHub said which one it started.
    let runID: Int64?
    /// GitHub's reason when it refused the request.
    let rejection: String?
    /// The dispatch's entry in the workspace's history, when one was kept.
    var historyID: Int64? = nil
}

/// A workflow dispatch GitHub accepted from this Mac: what was sent, without
/// the values that look secret.
struct CoreDispatchRecord: Equatable, Identifiable, Sendable {
    let id: Int64
    let workflowPath: String
    let ref: String
    let inputs: [String: String]
    /// Inputs whose values were not kept because they look secret.
    let omittedInputs: [String]
    let sentAt: Date
    /// 0 until the run it started is known.
    let runID: Int64
}

// MARK: Logs and run actions

enum CoreLogLineKind: Equatable, Sendable {
    case plain, error, warning, notice, command, group, endGroup, debug
}

struct CoreLogLine: Equatable, Identifiable, Sendable {
    /// Counts from 1 in the full log, including lines dropped by truncation.
    let number: Int64
    let text: String
    let kind: CoreLogLineKind
    /// The step running when the line was written; 0 when none matched.
    let stepNumber: Int64
    var id: Int64 { number }
}

enum CoreJobLogAvailability: Equatable, Sendable {
    case available
    /// GitHub no longer has the log.
    case expired
    /// The job has not finished; GitHub serves the log afterwards.
    case notReady
}

struct CoreJobLog: Equatable, Sendable {
    let access: CoreGitHubAccess
    let availability: CoreJobLogAvailability
    let lines: [CoreLogLine]
    /// Earlier lines were dropped to keep the log bounded.
    let truncated: Bool
    /// The log is larger than the Core reads: the lines end before the log does.
    var stoppedEarly = false

    static func failed(_ access: CoreGitHubAccess) -> CoreJobLog {
        CoreJobLog(access: access, availability: .available, lines: [], truncated: false)
    }
}

/// A job's whole log written to a file by the Core.
struct CoreSavedJobLog: Equatable, Sendable {
    let access: CoreGitHubAccess
    let availability: CoreJobLogAvailability
    /// The file, when the log was available.
    let file: URL?
    /// The log is larger than the Core reads: the file has its start.
    var stoppedEarly = false

    static func failed(_ access: CoreGitHubAccess) -> CoreSavedJobLog {
        CoreSavedJobLog(access: access, availability: .available, file: nil)
    }
}

enum CoreRunAction: Equatable, Sendable {
    case cancel
    case rerun
    case rerunFailed
    /// Re-runs one job of a finished run and the jobs that need it.
    case rerunJob(id: Int64)
    /// Approves the run's pending deployments the user may approve.
    case approveDeployments

    var title: String {
        switch self {
        case .cancel: "Cancel Run"
        case .rerun: "Re-run all jobs"
        case .rerunFailed: "Re-run failed jobs"
        case .rerunJob: "Re-run job"
        case .approveDeployments: "Approve deployment"
        }
    }
}

/// A run action checked against the run's current state, waiting for the
/// user's confirmation, or the reasons it cannot be taken now.
struct CorePreparedRunAction: Equatable, Sendable {
    let access: CoreGitHubAccess
    let actionID: String?
    let expiresAt: Date?
    let problems: [String]
    /// The run as GitHub reported it while preparing.
    let run: CoreWorkflowRun?
    /// For `.approveDeployments`: the environments that will be approved.
    var environments: [String] = []
    /// For `.rerunJob`: the job as GitHub reported it while preparing.
    var job: CoreRunJob? = nil
}

struct CoreRunActionResult: Equatable, Sendable {
    let access: CoreGitHubAccess
    /// Set when GitHub accepted the request; the outcome follows in the run.
    let acceptedAt: Date?
    /// GitHub's reason when it refused the request.
    let rejection: String?
}

/// An answer of the Core that says how GitHub answered.
protocol CoreGitHubAnswer {
    var access: CoreGitHubAccess { get }
}

extension CoreGitHubResult: CoreGitHubAnswer {}
extension CoreGitHubRefs: CoreGitHubAnswer {}
extension CoreGitHubRepository: CoreGitHubAnswer {}
extension CoreDispatchDefinition: CoreGitHubAnswer {}
extension CorePreparedDispatch: CoreGitHubAnswer {}
extension CoreDispatchResult: CoreGitHubAnswer {}
extension CoreRunWorkflow: CoreGitHubAnswer {}
extension CoreGitHubRunSearch: CoreGitHubAnswer {}
extension CoreJobLog: CoreGitHubAnswer {}
extension CoreSavedJobLog: CoreGitHubAnswer {}
extension CorePreparedRunAction: CoreGitHubAnswer {}
extension CoreRunActionResult: CoreGitHubAnswer {}
