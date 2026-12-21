import Foundation
import Testing
@testable import Runnir

@MainActor
@Suite(.timeLimit(.minutes(1)))
struct GlobalSearchTests {
    private let current = UUID()
    private let other = UUID()
    private let unreadable = UUID()

    private func record(_ id: UUID, _ name: String) -> WorkspaceRecord {
        WorkspaceRecord(id: id, path: "/repo/\(name)", name: name, bookmark: Data(), lastOpenedAt: Date())
    }

    private func run(_ id: Int64, title: String, conclusion: String = "success") -> CoreWorkflowRun {
        CoreWorkflowRun(id: id, workflowID: 3, name: "CI", displayTitle: title, runNumber: id, event: "push", status: "completed",
                        conclusion: conclusion, branch: "main", headSHA: "abc", actor: "ana", htmlURL: nil,
                        createdAt: Date(timeIntervalSince1970: 1_000_000), updatedAt: nil)
    }

    private func rig() async -> (GlobalSearchModel, FakeProvider, CoreHub) {
        let provider = FakeProvider()
        let hub = CoreHub(provider: provider)
        hub.startMonitoring()
        provider.ready()
        hub.attach(windowID: UUID(), workspaceID: current, path: "/repo/mobile-app")
        _ = await eventually { hub.session(for: current)?.coreID != nil }
        let records = [record(other, "web"), record(current, "mobile-app"), record(unreadable, "old")]
        let model = GlobalSearchModel(hub: hub, currentWorkspaceID: current, workspaces: { records })
        model.debounce = .milliseconds(5)
        return (model, provider, hub)
    }

    private var answer: CoreWorkspaceSearch {
        CoreWorkspaceSearch(workspaces: [
            CoreWorkspaceHits(workspaceID: other, isOpen: false, repository: "o/web", savedAt: Date(timeIntervalSinceNow: -3 * 86_400),
                              runs: [run(1, title: "Fix login on Safari")], runsMatched: 1,
                              pullRequests: [CoreSearchedPullRequest(number: 7, title: "Fix login redirect", state: "open", isDraft: false, author: "ana",
                                                                     headRef: "fix-login", htmlURL: URL(string: "https://github.com/o/web/pull/7"), updatedAt: nil)],
                              pullRequestsMatched: 1),
            CoreWorkspaceHits(workspaceID: UUID(), runs: [run(99, title: "Not registered")], runsMatched: 1),
            CoreWorkspaceHits(workspaceID: current, isOpen: true, repository: "o/mobile-app",
                              runs: [run(12, title: "Fix flaky login test", conclusion: "failure")], runsMatched: 31,
                              workflows: [CoreGitHubWorkflow(id: 4, name: "Login smoke", path: ".github/workflows/login.yml", state: "active", htmlURL: nil)],
                              workflowsMatched: 1),
            CoreWorkspaceHits(workspaceID: unreadable, problem: "Its saved data could not be read now."),
        ])
    }

    @Test func settingsAreFoundByNameKeywordAndDescription() {
        #expect(SettingsIndex.search("touch id").first?.id == "touch-id")
        #expect(SettingsIndex.search("password").first?.section == .runs, "a keyword")
        #expect(SettingsIndex.search("offline").first?.id == "job-logs", "a word of the description")
        #expect(SettingsIndex.search("notif").allSatisfy { $0.section == .notifications || $0.keywords.joined().contains("notif") })
        #expect(SettingsIndex.search("logs offline").map(\.id) == ["job-logs"], "every word has to match")
        #expect(SettingsIndex.search("zzzz").isEmpty && SettingsIndex.search("  ").isEmpty)
        #expect(SettingsIndex.search("pull request").first?.id == "notify-checks" || SettingsIndex.search("pull request").first?.id == "pr-shortcut")
    }

    @Test func everySettingsSectionCanBeFound() {
        for section in SettingsSection.allCases {
            #expect(SettingsIndex.items.contains { $0.section == section }, "\(section.title) has no entry in the search list")
        }
    }

    @Test func theWordsTheCoreReadMarkTheResults() async {
        let (model, provider, _) = await rig()
        var search = answer
        search.words = ["login"]
        provider.core.workspaceSearchResult = search
        model.update(query: "Login branch:main")
        #expect(model.words == ["login", "branch:main"], "before the answer, the typed words")
        #expect(await eventually { model.status == .done })
        #expect(model.words == ["login"], "the Core says which words are qualifiers")
        let marked = SearchText.marked("Fix login on Login", words: ["login"])
        let emphasized = marked.runs.filter { $0.inlinePresentationIntent == .stronglyEmphasized }.map { String(marked[$0.range].characters) }
        #expect(emphasized == ["login", "Login"])
        #expect(String(marked.characters) == "Fix login on Login")
    }

    @Test func resultsAreGroupedByKindWithTheWindowsWorkspaceFirst() async {
        let (model, provider, _) = await rig()
        provider.core.workspaceSearchResult = answer
        model.update(query: "login")
        #expect(await eventually { model.status == .done })
        let kinds = model.results.map(\.kind)
        #expect(kinds == kinds.sorted { $0.rawValue < $1.rawValue }, "kinds stay together")
        let runs = model.results.filter { $0.kind == .run }
        #expect(runs.map(\.workspaceName) == ["mobile-app", "mobile-app", "web"], "the open window's workspace first; a row for the rest of its 31 runs")
        #expect(runs[0].title == "Fix flaky login test" && runs[0].outcome == .failed)
        #expect(runs[1].isMore && runs[1].destination == .runsList(query: "login") && runs[1].title == "Show all 31 runs")
        #expect(runs[0].age == nil, "an open workspace's data is live")
        #expect(runs[2].age?.hasPrefix("saved ") == true, "a closed workspace says how old its data is")
        #expect(model.results.first { $0.kind == .pullRequest }?.destination == .pullRequest(URL(string: "https://github.com/o/web/pull/7")))
        #expect(model.results.first { $0.kind == .workflow }?.destination == .workflow(path: ".github/workflows/login.yml"))
        #expect(model.unreadable.map(\.name) == ["old"], "a workspace that could not be read is named, the others are shown")
        #expect(model.count(.runs) == 2, "the row for the rest is not counted")
    }

    @Test func settingsAnswerAtOnceAndTheCoreAddsTheRest() async {
        let (model, provider, _) = await rig()
        provider.core.workspaceSearchResult = answer
        model.update(query: "notifications")
        #expect(model.results.contains { $0.kind == .setting }, "no wait for the Core")
        #expect(await eventually { model.status == .done })
        #expect(model.results.contains { guard case .setting(.notifications, _) = $0.destination else { return false }; return $0.kind == .setting })
    }

    @Test func thisWorkspaceAsksTheCoreForOnlyItself() async {
        let (model, provider, _) = await rig()
        model.update(query: "login")
        #expect(await eventually { model.status == .done })
        #expect(Set(provider.core.workspaceSearchScopes.last ?? []) == [current, other, unreadable])
        model.scope = .thisWorkspace
        #expect(await eventually { provider.core.workspaceSearchScopes.last == [current] })
    }

    @Test func aCoreThatDoesNotAnswerStillSearchesSettings() async {
        let provider = FakeProvider()
        let model = GlobalSearchModel(hub: CoreHub(provider: provider), currentWorkspaceID: current, workspaces: { [] })
        model.debounce = .milliseconds(5)
        model.update(query: "telemetry")
        #expect(await eventually { model.status == .done || model.status == .unavailable })
        #expect(model.results.map(\.kind) == [.setting])
    }

    @Test func theKeysMoveThroughTheVisibleResultsAndTabsNarrowThem() async {
        let (model, provider, _) = await rig()
        provider.core.workspaceSearchResult = answer
        model.update(query: "login")
        #expect(await eventually { model.status == .done })
        #expect(model.selected?.id == model.results.first?.id)
        let total = model.visible.count
        model.moveSelection(by: 1)
        #expect(model.selected?.id == model.visible[1].id)
        model.moveSelection(by: -5)
        #expect(model.selected?.id == model.visible[0].id, "it stops at the first")
        model.moveSelection(by: total + 5)
        #expect(model.selected?.id == model.visible.last?.id, "and at the last")
        model.tab = .pullRequests
        #expect(model.visible.map(\.kind) == [.pullRequest] && model.selected?.kind == .pullRequest)
        model.tab = .workflows
        #expect(model.visible.allSatisfy { $0.kind == .workflow || $0.kind == .localRun })
    }

    @Test func clearingTheQueryEndsTheSearch() async {
        let (model, provider, _) = await rig()
        provider.core.workspaceSearchResult = answer
        model.update(query: "login")
        #expect(await eventually { model.status == .done })
        model.update(query: "  ")
        #expect(model.results.isEmpty && model.status == .idle && model.selection == nil)
    }

    @Test func aSearchResultTakesTheWindowToIt() {
        let state = AppState()
        state.go(to: .run(id: 7, number: 12))
        #expect(state.selectedSection == .runs && state.selectedRunID == 7)
        #expect(state.runsRequest == RunsListRequest(query: "#12", unlessSaved: 7))
        state.go(to: .runsList(query: "branch:main"))
        #expect(state.runsRequest == RunsListRequest(query: "branch:main"))
        state.go(to: .workflow(path: ".github/workflows/ci.yml"))
        #expect(state.selectedSection == .dashboard && state.overviewWorkflowPath == ".github/workflows/ci.yml")
        state.go(to: .localRuns)
        #expect(state.selectedSection == .workspace && state.workspaceTab == .localRun)
    }

    @Test func jobsAndLinesAreWorkflowResults() {
        let hits = CoreWorkspaceHits(workspaceID: current, isOpen: true,
                                     jobs: [CoreSearchedJob(workflowPath: ".github/workflows/ci.yml", workflowName: "CI", jobID: "lint", jobName: "Lint", line: 4)],
                                     jobsMatched: 1,
                                     fileLines: [CoreSearchedFileLine(workflowPath: ".github/workflows/ci.yml", line: 7, text: "- run: make lint")],
                                     fileLinesMatched: 1)
        let rows = GlobalSearchModel.results(from: hits, workspaceName: "mobile-app", query: "lint", now: Date())
        let job = rows.first { $0.kind == .job }
        let line = rows.first { $0.kind == .fileLine }
        #expect(job?.title == "Lint" && job?.detail == "CI · ci.yml" && job?.destination == .workflow(path: ".github/workflows/ci.yml"))
        #expect(line?.title == "- run: make lint" && line?.detail == ".github/workflows/ci.yml:7"
                && line?.destination == .fileLine(path: ".github/workflows/ci.yml", line: 7))
        #expect(GlobalSearchModel.Tab.workflows.includes(.job) && GlobalSearchModel.Tab.workflows.includes(.fileLine))
    }

    @Test func aLocalRunResultLeadsToThatRun() {
        let hits = CoreWorkspaceHits(workspaceID: current, isOpen: true,
                                     localRuns: [CoreSearchedLocalRun(executionID: "exec_9", scenario: "Push to main", workflowPaths: [], state: "failed",
                                                                      message: "", startedAt: nil)], localRunsMatched: 1)
        let rows = GlobalSearchModel.results(from: hits, workspaceName: "mobile-app", query: "push", now: Date())
        #expect(rows.first?.destination == .localRun(executionID: "exec_9"))
    }

    @Test func aFileLineAndALocalRunTakeTheWindowThere() {
        let state = AppState()
        state.go(to: .fileLine(path: ".github/workflows/ci.yml", line: 7))
        #expect(state.selectedSection == .workspace && state.workspaceTab == .editor)
        #expect(state.editorLineRequest?.path == ".github/workflows/ci.yml" && state.editorLineRequest?.line == 7)
        state.go(to: .localRun(executionID: "exec_9"))
        #expect(state.workspaceTab == .localRun && state.localRunToShow == "exec_9")
    }

    @Test func aWorkspaceWhoseFilesCannotBeReadSaysSo() async {
        let (model, provider, _) = await rig()
        provider.core.workspaceSearchResult = CoreWorkspaceSearch(workspaces: [
            CoreWorkspaceHits(workspaceID: current, isOpen: true, filesProblem: "Its workflow files could not be read; names are searched only."),
        ])
        model.update(query: "lint")
        _ = await eventually { model.status == .done }
        #expect(model.unreadable.contains { $0.name == "mobile-app" && $0.reason.contains("workflow files") })
    }

    @Test func filesAreShownWhenTheSavedDataCannotBeRead() async {
        let (model, provider, _) = await rig()
        provider.core.workspaceSearchResult = CoreWorkspaceSearch(workspaces: [
            CoreWorkspaceHits(workspaceID: current, isOpen: true, problem: "Its saved data could not be read now.",
                              jobs: [CoreSearchedJob(workflowPath: ".github/workflows/ci.yml", workflowName: "CI", jobID: "lint", jobName: "", line: 4)],
                              jobsMatched: 1),
        ])
        model.update(query: "lint")
        _ = await eventually { model.status == .done }
        #expect(model.unreadable.contains { $0.name == "mobile-app" })
        #expect(model.results.contains { $0.kind == .job }, "the jobs found in the folder are kept")
    }

    @Test func aSettingResultNamesItsItem() async {
        let (model, _, _) = await rig()
        model.update(query: "touch id")
        #expect(model.results.contains { $0.destination == .setting(.runs, item: "touch-id") })
    }

    @Test func everySettingHasAnAnchor() throws {
        let sources = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("Runnir")
        let files = try #require(FileManager.default.enumerator(at: sources, includingPropertiesForKeys: nil))
            .compactMap { $0 as? URL }
            .filter { $0.pathExtension == "swift" && !$0.path.contains("/Generated/") }
        let text = try files.map { try String(contentsOf: $0, encoding: .utf8) }.joined()
        let missing = SettingsIndex.items.map(\.id).filter { !text.contains(".settingsAnchor(\"\($0)\")") }
        #expect(missing.isEmpty, "Settings items without .settingsAnchor in their section: \(missing.joined(separator: ", "))")
    }

    @Test func theLocalRunListChoosesARunAndSaysWhenItsOutputIsGone() async {
        let (_, provider, hub) = await rig()
        provider.core.listedLocalRuns = [
            CoreListedLocalRun(executionID: "new", scenario: "Push to main", workflowPaths: [".github/workflows/ci.yml"], state: "succeeded",
                               message: "", startedAt: Date(), finishedAt: Date(), outputKept: false),
            CoreListedLocalRun(executionID: "old", scenario: "Pull request → main", workflowPaths: [], state: "failed",
                               message: "Docker is not running", startedAt: Date(timeIntervalSinceNow: -7200), finishedAt: nil, outputKept: false),
        ]
        let history = LocalRunHistoryModel()
        await history.load(hub: hub, workspaceID: current)
        #expect(history.runs.map(\.executionID) == ["new", "old"])
        await history.choose("old", current: nil, hub: hub, workspaceID: current)
        #expect(history.chosenID == "old" && history.viewed == nil && history.summary?.executionID == "old")
        await history.choose(nil, current: nil, hub: hub, workspaceID: current)
        #expect(history.chosenID == nil && history.summary == nil)
        #expect(LocalRunHistoryModel.goneNote == "Runnir keeps the output of the last 20 local runs until Runnir Core restarts.")
    }

    @Test func aKeptRunIsReadFromTheCoreWithoutANotification() async {
        let (_, provider, hub) = await rig()
        provider.core.listedLocalRuns = [CoreListedLocalRun(executionID: "exec_1", scenario: "Push to main", workflowPaths: [], state: "failed",
                                                            message: "", startedAt: Date(), finishedAt: Date(), outputKept: true)]
        let plan = CoreLocalRunPlan.oneLane(".github/workflows/probe.yml", jobs: [CoreLocalRunJob(id: "probe", support: .supported, selected: true)])
        provider.core.localOutputs = [CoreLocalRunOutput(
            executionID: "exec_1", repositoryID: "repo", state: .failed, phase: .finished, lines: [], discarded: false,
            lastSequence: 0, jobs: [], plan: plan, startedAt: Date(), finishedAt: Date(), exitCode: 1, message: nil, cleanupProblem: nil)]
        let history = LocalRunHistoryModel()
        await history.load(hub: hub, workspaceID: current)
        await history.choose("exec_1", current: nil, hub: hub, workspaceID: current)
        #expect(history.viewed?.executionID == "exec_1" && history.viewed?.isFinished == true)
        #expect(history.viewed?.onFinish == nil, "a past run does not notify again")
    }

    @Test func aRunOlderThanTheNewestFiftyIsListedForTheSearch() async {
        let (_, provider, hub) = await rig()
        provider.core.listedLocalRuns = (0..<150).map {
            CoreListedLocalRun(executionID: "run_\($0)", scenario: "Push to main", workflowPaths: [], state: "succeeded",
                               message: "", startedAt: Date(), finishedAt: Date(), outputKept: false)
        }
        let history = LocalRunHistoryModel()
        await history.choose("run_149", current: nil, hub: hub, workspaceID: current)
        #expect(history.summary?.executionID == "run_149")
    }

    @Test func aRunChosenBeforeTheRepositoryOpenedIsReadOnceItIs() async {
        let (_, provider, hub) = await rig()
        provider.core.listedLocalRuns = [CoreListedLocalRun(executionID: "exec_1", scenario: "", workflowPaths: [], state: "failed",
                                                            message: "", startedAt: Date(), finishedAt: Date(), outputKept: true)]
        provider.core.localOutputs = [CoreLocalRunOutput(
            executionID: "exec_1", repositoryID: "repo", state: .failed, phase: .finished, lines: [], discarded: false, lastSequence: 0, jobs: [],
            plan: .oneLane(".github/workflows/ci.yml", jobs: []), startedAt: Date(), finishedAt: Date(), exitCode: 1, message: nil, cleanupProblem: nil)]
        let history = LocalRunHistoryModel()
        // The search chose it while the Core had not opened the repository.
        await history.choose("exec_1", current: nil, hub: nil, workspaceID: current)
        #expect(history.chosenID == "exec_1" && history.viewed == nil)
        await history.refresh(current: nil, hub: hub, workspaceID: current)
        #expect(history.viewed?.executionID == "exec_1")
    }

    @Test func onlyARunStartedSinceTheLastRefreshReplacesTheChosenOne() async {
        let (_, provider, hub) = await rig()
        provider.core.listedLocalRuns = [CoreListedLocalRun(executionID: "old", scenario: "", workflowPaths: [], state: "failed",
                                                            message: "", startedAt: Date(), finishedAt: Date(), outputKept: false)]
        let plan = CoreLocalRunPlan.oneLane(".github/workflows/ci.yml", jobs: [])
        let running = LocalRunModel(executionID: "running", workspaceID: current, plan: plan)
        let history = LocalRunHistoryModel()
        await history.refresh(current: running, hub: hub, workspaceID: current)
        await history.choose("old", current: running, hub: hub, workspaceID: current)
        await history.refresh(current: running, hub: hub, workspaceID: current)
        #expect(history.chosenID == "old", "a run already running when the tab opened keeps the choice")
        let next = LocalRunModel(executionID: "next", workspaceID: current, plan: plan)
        await history.refresh(current: next, hub: hub, workspaceID: current)
        #expect(history.chosenID == nil, "a new run is shown")
    }

    @Test func goingBackToTheCurrentRunWhileAPastOneLoadsStopsTheSpinner() async {
        let (_, provider, hub) = await rig()
        provider.core.listedLocalRuns = [CoreListedLocalRun(executionID: "old", scenario: "", workflowPaths: [], state: "failed",
                                                            message: "", startedAt: Date(), finishedAt: Date(), outputKept: true)]
        let history = LocalRunHistoryModel()
        let past = Task { await history.choose("old", current: nil, hub: hub, workspaceID: current) }
        await Task.yield()
        await history.choose(nil, current: nil, hub: hub, workspaceID: current)
        await past.value
        #expect(history.chosenID == nil && !history.isLoading && history.viewed == nil)
    }
}
