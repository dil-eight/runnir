import Foundation
import Testing
@testable import Runnir

/// What the app answers for a local run the Core starts for an MCP client
/// (docs/superpowers/specs/2026-12-08-standalone-cli-design.md). The start
/// itself is tested in core/internal/localstart.
@MainActor
@Suite(.timeLimit(.minutes(1)))
struct McpLocalRunTests {
    static let ci = ".github/workflows/ci.yml"

    private static func plan(blockers: [String] = [], host: Bool = false, unsandboxed: Bool = false) -> CoreLocalRunPlan {
        var jobs = [CoreLocalRunJob(id: "test", support: .supported, selected: true)]
        if host { jobs.append(CoreLocalRunJob(id: "mac", support: .host, selected: true)) }
        var plan = CoreLocalRunPlan.oneLane(ci, name: "CI", jobs: jobs)
        plan.secrets = ["API_KEY"]
        plan.variables = ["REGION"]
        plan.blockers = blockers
        if host { plan.hostJobs = ["CI › mac"] }
        plan.hostUnsandboxed = unsandboxed
        return plan
    }

    /// A ready hub with a workspace whose Core plans `plan`, and a desktop
    /// that starts runs through it.
    private func rig(_ plan: CoreLocalRunPlan, store: any LocalRunValueStoring = InMemoryLocalRunValueStore())
        async -> (FakeMcpDesktop, WorkspaceRecord, FakeCore, CoreHub) {
        let (hub, id, fake) = await makeWorkspaceHub {
            $0.preparedLocalRun = CorePreparedLocalRun(readiness: FakeCore.readyTools, plan: plan, confirmationID: "local_1", expiresAt: Date())
        }
        let record = WorkspaceRecord(id: id, path: "/repo/a", name: "a", bookmark: Data(), lastOpenedAt: Date())
        let desktop = FakeMcpDesktop(workspaces: [record], workflows: [], store: store)
        desktop.mcpHub = hub
        return (desktop, record, fake, hub)
    }

    private func request(_ tool: CoreMcpTool, id: String = "m", keys: [LocalRunValueKey] = [], jobs: [String] = [],
                         executionID: String = "") -> CoreMcpRequest {
        CoreMcpRequest(id: id, client: "claude-code", tool: tool, repository: "/repo/a", set: "", secrets: [], variables: [],
                       action: true, keys: keys, jobs: jobs, executionID: executionID)
    }

    @Test func savedValuesOfTheKeysAskedAreAnswered() async throws {
        let store = InMemoryLocalRunValueStore()
        let (desktop, record, _, _) = await rig(Self.plan(), store: store)
        let own = LocalRunValueKey(kind: .secret, name: "API_KEY", environment: "production")
        let shared = LocalRunValueKey(kind: .secret, name: "API_KEY")
        try await store.save(workspaceID: record.id, key: shared, value: "repo")
        try await store.save(workspaceID: record.id, key: own, value: "prod")
        try await store.save(workspaceID: record.id, key: LocalRunValueKey(kind: .secret, name: "OTHER"), value: "not asked")
        let answer = await McpRequestHandler(desktop: desktop).answer(
            request(.readRunValues, keys: [own, shared, LocalRunValueKey(kind: .variable, name: "REGION")]))
        #expect(answer == .runValues(CoreMcpRunValues(values: [own: "prod", shared: "repo"])))
        #expect(desktop.opened.last?.1 == false, "reading values opens the window behind")
    }

    @Test func aValueKeychainRefusesIsNamed() async throws {
        let key = LocalRunValueKey(kind: .secret, name: "API_KEY")
        let (desktop, _, _, _) = await rig(Self.plan(), store: RefusingValueStore(saved: [key]))
        let answer = await McpRequestHandler(desktop: desktop).answer(request(.readRunValues, keys: [key]))
        #expect(answer == .runValues(CoreMcpRunValues(refused: [key])))
    }

    @Test func nothingForARunIsAnsweredWhileActionsAreOff() async {
        let (desktop, _, _, _) = await rig(Self.plan())
        desktop.mcpActionsAllowed = false
        let handler = McpRequestHandler(desktop: desktop)
        for tool in [CoreMcpTool.readRunValues, .confirmUnsandboxed, .showLocalRun] {
            #expect(await handler.answer(request(tool)) == .refusal(McpRequestHandler.actionsOff))
        }
        #expect(desktop.opened.isEmpty && desktop.mcpRunPrompt == nil)
    }

    @Test func withoutTheSandboxTheUserDecides() async throws {
        let (desktop, _, _, _) = await rig(Self.plan(host: true, unsandboxed: true))
        let handler = McpRequestHandler(desktop: desktop)
        let asked = request(.confirmUnsandboxed, jobs: ["CI › mac"])

        let cancelled = Task { await handler.answer(asked) }
        let prompt = try #require(await waitForRunPrompt(desktop))
        #expect(prompt.client == "Claude Code" && prompt.jobs == ["CI › mac"] && prompt.windowID == desktop.windowID)
        #expect(desktop.opened.last?.1 == true, "the window comes to the front")
        prompt.cancel()
        #expect(await cancelled.value == .refusal("Cancelled in Runnir; nothing ran."))
        #expect(desktop.mcpRunPrompt == nil)

        let ran = Task { await handler.answer(asked) }
        try #require(await waitForRunPrompt(desktop)).run()
        #expect(await ran.value == .done)
        #expect(desktop.mcpRunPrompt == nil)
    }

    /// One question about a run without the sandbox at a time; the second
    /// call is refused, and the first's question stays until it is answered
    /// or its call stops waiting.
    @Test func aSecondSandboxQuestionWaitsItsTurn() async throws {
        let (desktop, _, _, _) = await rig(Self.plan(host: true, unsandboxed: true))
        let handler = McpRequestHandler(desktop: desktop)
        let first = Task { await handler.answer(request(.confirmUnsandboxed, jobs: ["CI › mac"])) }
        let shown = try #require(await waitForRunPrompt(desktop))
        #expect(await handler.answer(request(.confirmUnsandboxed, id: "m2", jobs: ["CI › mac"]))
            == .refusal("Runnir is already asking about another run; answer that first, then try again."))
        #expect(desktop.mcpRunPrompt === shown)
        handler.withdraw("m")
        #expect(await first.value == .refusal(McpUnsandboxedPrompt.gone))
        #expect(desktop.mcpRunPrompt == nil)
    }

    @Test func aRunTheCoreStartedIsShown() async throws {
        let (desktop, record, fake, hub) = await rig(Self.plan())
        fake.localOutputs = [CoreLocalRunOutput(executionID: "exec_1", repositoryID: "repo", state: .running, phase: .running, lines: [],
                                                discarded: false, lastSequence: 0, jobs: [], plan: Self.plan(), startedAt: Date(), finishedAt: nil,
                                                exitCode: nil, message: nil, cleanupProblem: nil, startedBy: "claude-code")]
        let handler = McpRequestHandler(desktop: desktop)
        #expect(await handler.answer(request(.showLocalRun, executionID: "exec_1")) == .done)
        let run = try #require(hub.session(for: record.id)?.localRun)
        #expect(run.executionID == "exec_1" && run.startedBy == "claude-code" && !run.isFinished)
        #expect(desktop.shownRuns == [desktop.windowID])
        // Asked again, the run shown stays the one followed.
        #expect(await handler.answer(request(.showLocalRun, executionID: "exec_1")) == .done)
        #expect(hub.session(for: record.id)?.localRun === run)
        run.stopFollowing()
    }

    @Test func aRunTheCoreForgotIsNotShown() async {
        let (desktop, record, _, hub) = await rig(Self.plan())
        #expect(await McpRequestHandler(desktop: desktop).answer(request(.showLocalRun, executionID: "exec_9"))
            == .refusal("Runnir Core holds no local run exec_9."))
        #expect(hub.session(for: record.id)?.localRun == nil && desktop.shownRuns.isEmpty)
    }

    @Test func theRequestsCarryTheirQuestionsOverGRPC() {
        let request = GRPCCoreService.map(Runnir_Core_V1_McpRequest.with {
            $0.id = "mcp_1"
            $0.tool = .readRunValues
            $0.action = true
            $0.keys = [.with { $0.name = "API_KEY"; $0.secret = true; $0.environment = "production" }, .with { $0.name = "REGION" }]
        })
        #expect(request.tool == .readRunValues && request.action)
        #expect(request.keys == [LocalRunValueKey(kind: .secret, name: "API_KEY", environment: "production"),
                                 LocalRunValueKey(kind: .variable, name: "REGION")])
        let confirm = GRPCCoreService.map(Runnir_Core_V1_McpRequest.with { $0.tool = .confirmUnsandboxed; $0.jobs = ["CI › mac"] })
        #expect(confirm.tool == .confirmUnsandboxed && confirm.jobs == ["CI › mac"])
        let show = GRPCCoreService.map(Runnir_Core_V1_McpRequest.with { $0.tool = .showLocalRun; $0.executionID = "exec_1" })
        #expect(show.tool == .showLocalRun && show.executionID == "exec_1")
    }

    private func waitForRunPrompt(_ desktop: FakeMcpDesktop) async -> McpUnsandboxedPrompt? {
        for _ in 0..<200 {
            if let prompt = desktop.mcpRunPrompt { return prompt }
            try? await Task.sleep(for: .milliseconds(10))
        }
        return nil
    }
}

/// A store that lists its names and gives no value, as a locked Keychain.
private struct RefusingValueStore: LocalRunValueStoring {
    struct Refused: Error {}
    let saved: Set<LocalRunValueKey>
    func keys(workspaceID: UUID) async throws -> Set<LocalRunValueKey> { saved }
    func value(workspaceID: UUID, key: LocalRunValueKey) async throws -> String? { throw Refused() }
    func save(workspaceID: UUID, key: LocalRunValueKey, value: String) async throws { throw Refused() }
    func remove(workspaceID: UUID, key: LocalRunValueKey) async throws { throw Refused() }
    func removeAll(workspaceID: UUID) async throws { throw Refused() }
}

@Suite struct McpClientNameTests {
    @Test func knownClientsHaveTheirNames() {
        #expect(McpClientName.display("claude-code") == "Claude Code")
        #expect(McpClientName.display("codex-mcp-client") == "Codex")
        #expect(McpClientName.display("") == "An MCP client")
        #expect(McpClientName.display("zed") == "zed")
    }
}
