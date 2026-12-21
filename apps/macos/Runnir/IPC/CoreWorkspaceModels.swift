import Foundation

/// Where a workspace's activity comes from, as the Core says.
enum CoreActivitySource: Equatable, Sendable {
    /// Nothing is saved for the repository the origin points at now.
    case none
    /// Read from this Mac; no sync pass reached GitHub since the Core started.
    case cache
    /// A sync pass reached GitHub since the Core started.
    case live
}

/// How fresh a workspace's cached activity is.
struct CoreActivityFreshness: Equatable, Sendable {
    var source: CoreActivitySource = .none
    /// A sync pass is running.
    var syncing = false
    /// The last pass's outcome, or why there is none; nil before the first.
    var access: CoreGitHubAccess?
    /// When the last pass ended.
    var checkedAt: Date?
    /// When a pass last got answers from GitHub (new data or none).
    var syncedAt: Date?
    /// When the saved data last changed.
    var changedAt: Date?
    /// Reading pull requests: nil before a read, else .ok or why not.
    var pullRequestsAccess: CoreGitHubAccess?
}

/// A workspace's GitHub activity as saved by the Core.
struct CoreWorkspaceActivity: Equatable, Sendable {
    var runs: [CoreWorkflowRun]
    var workflows: [CoreGitHubWorkflow]
    var freshness: CoreActivityFreshness
    /// The changes of `runs`, newest first.
    var changes: [CoreRunChange] = []
    var concurrencyHints: [CoreConcurrencyHint] = []
    /// Every run the Core keeps for the workspace.
    var cachedRuns = 0
    /// GitHub has no run older than the oldest kept.
    var historyComplete = false
    /// What this Mac saved the workspace, one total per kind.
    var savings: [CoreSaving] = []
    /// How the workspace's saved data stands when the user should know.
    var storageNotice: CoreStorageNotice?
    /// Why the repository shows nothing, when it does not; the Core tells the
    /// cases apart.
    var actionsState: CoreActionsState = .unknown
    /// Another CI the repository's root files show, when it has no workflows.
    var otherCI: CoreOtherCI?
}

/// A CI system other than GitHub Actions, named from the files at the root of
/// a repository. Runnir only works with GitHub Actions; the name is for the
/// words on the empty screen and for the "I want this supported" request.
enum CoreOtherCI: CaseIterable, Equatable, Sendable {
    case jenkins, gitLabCI, azurePipelines, circleCI, bitbucketPipelines, travisCI, drone, buildkite, teamCity

    /// The product's own name, which stays as written in every language.
    var name: String {
        switch self {
        case .jenkins: "Jenkins"
        case .gitLabCI: "GitLab CI"
        case .azurePipelines: "Azure Pipelines"
        case .circleCI: "CircleCI"
        case .bitbucketPipelines: "Bitbucket Pipelines"
        case .travisCI: "Travis CI"
        case .drone: "Drone"
        case .buildkite: "Buildkite"
        case .teamCity: "TeamCity"
        }
    }
}

/// What a repository's GitHub Actions looks like, for the screens that would
/// otherwise be empty. `.unknown` is before the first read and whenever
/// GitHub could not be read: the access banners speak then.
enum CoreActionsState: Equatable, Sendable {
    case unknown
    case hasRuns
    /// Workflows exist, none has run yet.
    case noRuns
    case noWorkflows
    /// Actions is turned off for the repository.
    case disabled
    /// GitHub refused the list of workflows although it showed the runs.
    case listFailed

    /// A state with nothing to list: the screens say why instead of staying blank.
    var isEmpty: Bool { self == .noRuns || self == .noWorkflows || self == .disabled || self == .listFailed }
}

/// The workspace's saved data was recovered when it was opened, or lives in
/// memory only.
struct CoreStorageNotice: Equatable, Sendable {
    /// `.persistent` after a recovery, or `.memoryOnly`.
    let state: CoreStorageState
    /// What recovery did, or why the data is in memory.
    let note: String
    /// The folder of recovery copies, while it holds one.
    var recoveryPath: String?
}

/// What a saving total counts.
enum CoreSavingKind: Equatable, Sendable {
    /// Local runs that ended with a result, in the minutes GitHub would have
    /// billed for their jobs (each rounded up to a whole minute).
    case localRuns
}

/// One running total of what this Mac saved the workspace.
struct CoreSaving: Equatable, Sendable {
    let kind: CoreSavingKind
    let minutes: Int
    /// Runs, for `.localRuns`.
    let count: Int
    /// When the first one was counted.
    let since: Date?
}

/// What a change shows of its pull request.
struct CoreChangePullRequest: Equatable, Sendable {
    let number: Int64
    let title: String
    /// "open", "closed" or "merged"; empty when the Core has not read it yet.
    let state: String
    let draft: Bool
    let author: String
    let htmlURL: URL?
    let headBranch: String
    let baseBranch: String
    let mergedAt: Date?
}

enum CoreRunChangeSectionKind: Equatable, Sendable { case afterMerge, latestCommit, commit }

/// A change's runs on one commit.
struct CoreRunChangeSection: Equatable, Sendable {
    let kind: CoreRunChangeSectionKind
    let headSHA: String
    let branch: String
    let commitTitle: String
    /// The newest run of each workflow and event, newest first.
    let runIDs: [Int64]
    /// The other runs of those workflows and events on this commit.
    let repeatRunIDs: [Int64]
}

/// A pull request with every run linked to it, or a commit with the runs
/// that have no link.
struct CoreRunChange: Equatable, Identifiable, Sendable {
    /// "pr:142" or "commit:<sha>".
    let id: String
    let pullRequest: CoreChangePullRequest?
    let status: CorePullRequestCI
    let latestAt: Date?
    let sections: [CoreRunChangeSection]
    let olderRunIDs: [Int64]
    let olderCommits: Int
}

/// A concurrency block would have stopped superseded runs of a workflow.
struct CoreConcurrencyHint: Equatable, Sendable {
    let workflowID: Int64
    let path: String
    let runs: Int
    let overlapMinutes: Int
    let runIDs: [Int64]
    let pullRequests: [Int64]
}

/// What a request for older runs did.
/// What a search over the runs saved on this Mac found: the matching runs of
/// the activity cache, by id (the app holds them already), and the matches
/// only the search index knows.
struct CoreRunSearch: Equatable, Sendable {
    var cachedRunIDs: [Int64] = []
    var indexedRuns: [CoreWorkflowRun] = []
    var cachedSearched = 0
    var indexedSearched = 0
    /// Parts of the query that could not be used.
    var problems: [String] = []
}

/// An event that happens to the current branch's change (B31).
struct CoreScenario: Equatable, Hashable, Sendable {
    enum Kind: Equatable, Hashable, Sendable { case pullRequest, push, merge, tag, manual, schedule }

    let kind: Kind
    /// The base, the branch pushed or merged into, the tag; empty for a manual start and the schedule.
    let target: String
    /// "Pull request → main".
    let title: String
}

/// The files the change touches, as the scenario's paths filters read them.
struct CoreFlowChanges: Equatable, Sendable {
    /// The scenario reads paths filters at all.
    var applies = false
    /// git said which files changed; otherwise paths filters are unknown.
    var known = false
    var count = 0
    var against = ""
    var note = ""
}

/// A job of a lane, laid out by its needs.
/// A job's GITHUB_TOKEN permissions, worked out from the workflow files.
struct CoreJobPermissions: Equatable, Sendable {
    enum Source: Equatable, Sendable {
        case job, workflow
        /// Neither has a block: the repository's default on GitHub, not known.
        case repositoryDefault
        /// An expression or a block that does not parse.
        case unknown
    }
    enum Level: Equatable, Sendable { case none, read, write }
    enum CalledState: Equatable, Sendable { case read, remote, unreadable, callerUnknown }
    struct Scope: Equatable, Sendable {
        let scope: String
        let level: Level
    }
    struct Missing: Equatable, Sendable {
        let scope: String
        let asked: Level
        let given: Level
    }
    /// What a called reusable workflow asks for, and what the job lacks.
    struct Called: Equatable, Sendable {
        let state: CalledState
        let asked: [Scope]
        let missing: [Missing]
    }

    let source: Source
    /// Sorted by scope; empty when `all` is set.
    let scopes: [Scope]
    /// "read-all", "write-all" or "none" for {}.
    let all: String
    let called: Called?
}

struct CoreFlowJob: Equatable, Identifiable, Sendable {
    let id: String
    let name: String
    let needs: [String]
    let column: Int
    /// Runs of the matrix: 0 without one, -1 when known only at run time.
    let matrix: Int
    /// The environment a gate deploys to.
    let environment: String
    /// The if it depends on, when the scenario cannot tell.
    let condition: String
    /// Why it does not run in the scenario; empty when it runs.
    let skipped: String
    let manual: Bool
    let manualInputs: [String: String]
    let uses: String
    /// Its token permissions; nil when the Core sent none.
    var permissions: CoreJobPermissions? = nil

    var job: CoreJob { CoreJob(id: id, name: name, needs: needs, manual: manual, manualInputs: manualInputs) }
}

/// One workflow of a scenario.
struct CoreFlowLane: Equatable, Identifiable, Sendable {
    enum Kind: Equatable, Sendable { case direct, chained, byHand }

    let path: String
    let name: String
    let kind: Kind
    /// The lane a chained lane follows.
    let after: String
    let afterPath: String
    /// What starts it: "pull_request · branches main · paths ✓".
    let why: String
    let jobs: [CoreFlowJob]
    /// The newest saved run of the workflow for the scenario.
    let run: CoreWorkflowRun?
    /// The short SHA of the run when it is not the commit checked out.
    let statusesFrom: String
    let parseError: String

    var id: String { path }
}

struct CoreSkippedWorkflow: Equatable, Identifiable, Sendable {
    let path: String
    let name: String
    let reason: String
    var id: String { path }
}

/// The pipeline of the change in one scenario.
struct CoreFlow: Equatable, Sendable {
    var scenarios: [CoreScenario] = []
    /// nil when the workflows react to nothing.
    var scenario: CoreScenario?
    /// The base of the current branch's open pull request; empty without one.
    var pullRequestBase = ""
    var changes = CoreFlowChanges()
    var lanes: [CoreFlowLane] = []
    var skipped: [CoreSkippedWorkflow] = []
}

/// What the global search found in the saved data of one workspace.
struct CoreWorkspaceHits: Equatable, Identifiable, Sendable {
    let workspaceID: UUID
    var id: UUID { workspaceID }
    /// The workspace is open in the Core; otherwise its data was read from
    /// disk as the last session left it.
    var isOpen = false
    /// "owner/name" of the saved data; empty when nothing was saved.
    var repository = ""
    /// When the saved data was last read from GitHub.
    var savedAt: Date?
    /// Why the workspace could not be searched; nil when it was.
    var problem: String?
    var runs: [CoreWorkflowRun] = []
    var runsMatched = 0
    var pullRequests: [CoreSearchedPullRequest] = []
    var pullRequestsMatched = 0
    var workflows: [CoreGitHubWorkflow] = []
    var workflowsMatched = 0
    var localRuns: [CoreSearchedLocalRun] = []
    var localRunsMatched = 0
    var jobs: [CoreSearchedJob] = []
    var jobsMatched = 0
    var fileLines: [CoreSearchedFileLine] = []
    var fileLinesMatched = 0
    /// Why the folder's workflow files could not be searched; nil when they were.
    var filesProblem: String?

    var isEmpty: Bool { runsMatched + pullRequestsMatched + workflowsMatched + localRunsMatched == 0 }
}

/// A pull request as the activity cache saved it.
struct CoreSearchedPullRequest: Equatable, Identifiable, Sendable {
    let number: Int64
    var id: Int64 { number }
    let title: String
    /// "open", "closed" or "merged".
    let state: String
    let isDraft: Bool
    let author: String
    let headRef: String
    let htmlURL: URL?
    let updatedAt: Date?
}

/// A local run as a workspace's history keeps it.
struct CoreSearchedLocalRun: Equatable, Identifiable, Sendable {
    let executionID: String
    var id: String { executionID }
    /// The scenario's title: "Pull request → main".
    let scenario: String
    /// The workflows it ran, in run order.
    let workflowPaths: [String]
    /// "queued", "running", "succeeded", "failed", "cancelled" or "interrupted".
    let state: String
    let message: String
    let startedAt: Date?
}

/// A job of a workflow file the global search found.
struct CoreSearchedJob: Equatable, Sendable {
    let workflowPath: String
    let workflowName: String
    let jobID: String
    let jobName: String
    /// Where its key is in the file, from 1; 0 when unknown.
    let line: Int
}

/// A line of a workflow file the global search found.
struct CoreSearchedFileLine: Equatable, Sendable {
    let workflowPath: String
    let line: Int
    let text: String
}

/// One of a workspace's local runs, for the Local run tab's list.
struct CoreListedLocalRun: Equatable, Identifiable, Sendable {
    let executionID: String
    var id: String { executionID }
    let scenario: String
    let workflowPaths: [String]
    /// "queued", "running", "succeeded", "failed", "cancelled" or "interrupted".
    let state: String
    let message: String
    let startedAt: Date?
    let finishedAt: Date?
    /// Runnir Core still holds its output.
    let outputKept: Bool
}

struct CoreWorkspaceSearch: Equatable, Sendable {
    var workspaces: [CoreWorkspaceHits] = []
    /// Parts of the query that could not be used.
    var problems: [String] = []
    /// The query's words without its qualifiers, as the Core read them: what
    /// a result is marked by.
    var words: [String] = []
}

/// Why a step of a deep search on GitHub ended.
enum CoreSearchStop: Equatable, Sendable {
    /// GitHub has no older run for the query.
    case done
    /// The pages of this step are read; going on starts from the cursor.
    case budget
    case rateLimited
    case unavailable
    /// Another deep search of this repository is running.
    case busy
}

/// One step of a deep search on GitHub.
struct CoreGitHubRunSearch: Equatable, Sendable {
    let access: CoreGitHubAccess
    var runs: [CoreWorkflowRun] = []
    /// Where the next step starts; nil when the search is done.
    var nextCursor: Date?
    /// The creation time of the oldest run read so far.
    var lookedBackTo: Date?
    var pages = 0
    var runsRead = 0
    var stop: CoreSearchStop = .unavailable
    var problems: [String] = []

    static func failed(_ access: CoreGitHubAccess) -> CoreGitHubRunSearch {
        CoreGitHubRunSearch(access: access)
    }
}

struct CoreOlderRuns: Equatable, Sendable {
    let access: CoreGitHubAccess
    let added: Int
    let historyComplete: Bool
    let budgetReached: Bool
}

/// Why the Core did not add the concurrency block.
enum CoreConcurrencyRefusal: Equatable, Sendable {
    case alreadyPresent, noJobs, notBlockMapping, parseError, tooLarge

    var message: String {
        switch self {
        case .alreadyPresent: "This workflow already has a concurrency setting, so nothing was added."
        case .noJobs: "This workflow has no jobs key, so there is nowhere to add the block."
        case .notBlockMapping: "Runnir adds the block only to a workflow written as a plain YAML mapping. Add it by hand."
        case .parseError: "This workflow can't be read as YAML. Fix it first, then try again."
        case .tooLarge: "This workflow file is larger than 1 MiB."
        }
    }
}

enum CoreConcurrencyInsertion: Equatable, Sendable {
    case inserted(content: String, firstLine: Int, lastLine: Int)
    case refused(CoreConcurrencyRefusal)
}

enum CoreStorageState: Equatable, Sendable {
    case persistent
    /// Kept in memory for now; the note says why.
    case memoryOnly
    /// Nothing on this Mac.
    case absent
}

/// What one workspace keeps on this Mac.
struct CoreWorkspaceStorage: Equatable, Identifiable, Sendable {
    let workspaceID: UUID
    let state: CoreStorageState
    /// Why it is in memory, or what recovery did.
    let note: String?
    let isOpen: Bool
    let databaseBytes: UInt64
    let logBytes: UInt64
    let cachedRuns: Int
    let localRuns: Int
    let recoveryCopies: Int
    /// Runs in the search index.
    var indexedRuns = 0
    /// The folder of recovery copies, while it holds one.
    var recoveryPath: String?
    var id: UUID { workspaceID }
}

struct CoreStorageUsage: Equatable, Sendable {
    let workspaces: [CoreWorkspaceStorage]
    let keepJobLogs: Bool
}

enum CoreAnalyticsLevel: CaseIterable, Sendable {
    /// Nothing is counted or sent.
    case off
    /// First launch and saved minutes, without an id. The default.
    case basic
    /// Basic plus screens, overlays, actions and how runs and syncs turn
    /// out, with a random analytics id.
    case full
}

struct CoreAnalyticsCounter: Equatable, Sendable {
    let name: String
    let value: UInt64
}

/// The Core's analytics ledger, as `GetAnalytics` reports it.
struct CoreAnalytics: Equatable, Sendable {
    let level: CoreAnalyticsLevel
    let promptAnswered: Bool
    /// A build of a tag with the ledger on disk: batches are sent.
    let sendingAvailable: Bool
    /// The ledger is on disk; without it there is no question and no level to choose.
    let persistent: Bool
    /// Set only at `.full`.
    let analyticsID: String?
    /// Counts sealed and waiting to be sent, by name.
    let sealed: [CoreAnalyticsCounter]
    /// Today's counts, sealed tomorrow, by name.
    let today: [CoreAnalyticsCounter]
}

/// What the Usage analytics level counts: a screen, an overlay, an action
/// or something that ends on its own, each in a product area. Raw values
/// are the proto's `UsageEvent` numbers; a test keeps the names the same.
enum UsageEvent: Int, CaseIterable, Sendable {
    case screenOverviewPage = 1,
         screenWorkflowsList,
         screenRunsList,
         screenLocalRunHistory,
         screenEditorWorkflow,
         screenSecretsValues,
         screenWorkspacesManager,
         screenGithubManager
    case overlayRunsDispatch,
         overlayRunsSkippedJob,
         overlayLocalRunReview,
         overlayLocalRunLimits,
         overlayEditorFileName,
         overlayLogsViewer,
         overlayGithubConnect,
         overlayGithubEnterpriseServer,
         overlaySettingsAccount,
         overlaySettingsRuns,
         overlaySettingsNotifications,
         overlaySettingsPullRequests,
         overlaySettingsTools,
         overlaySettingsStorage,
         overlaySettingsPrivacy,
         overlaySearchGlobal,
         overlayNotificationsPanel,
         overlayPullRequestsMenuBar,
         overlayAppBugReport
    case actionWorkflowsFavorite,
         actionRunsDispatch,
         actionRunsCancel,
         actionRunsRerun,
         actionLocalRunRun,
         actionEditorSave,
         actionEditorCreate,
         actionEditorRename,
         actionEditorValidate,
         actionEditorInsertConcurrency,
         actionSecretsImportEnv,
         actionPresetsSave,
         actionPresetsApply,
         actionLogsSave,
         actionGithubOpenOnGithub,
         actionAppReportBug
    case asyncLocalRunSucceeded,
         asyncLocalRunFailed,
         asyncLocalRunCancelled,
         asyncGithubSyncFailed,
         asyncGithubRateLimited,
         asyncGithubTokenRejected,
         asyncNotificationsDelivered,
         asyncAppCoreRestarted
    case overlaySettingsAbout = 52
    case overlaySettingsMcp = 53
    case actionLocalRunClicked = 54
    case asyncWorkspacesFirstOpened = 55
    case asyncCiDetectedJenkins = 56
    case asyncCiDetectedGitlabCi = 57
    case asyncCiDetectedAzurePipelines = 58
    case asyncCiDetectedCircleci = 59
    case asyncCiDetectedBitbucketPipelines = 60
    case asyncCiDetectedTravisCi = 61
    case asyncCiDetectedDrone = 62
    case asyncCiDetectedBuildkite = 63
    case asyncCiDetectedTeamcity = 64
    case screenDeploymentsList = 65
}
