import Foundation
import SwiftProtobuf
import Testing
@testable import Runnir

@Suite struct DeploymentMappingTests {
    @Test func aDeploymentIsMappedWithItsRun() {
        let message = Runnir_Core_V1_Deployment.with {
            $0.id = 12
            $0.sha = "bbbbbbb222"
            $0.ref = "v1.2.0"
            $0.creator = "octocat"
            $0.createdAt = Google_Protobuf_Timestamp(date: Date(timeIntervalSince1970: 1_000))
            $0.state = .failure
            $0.stateAt = Google_Protobuf_Timestamp(date: Date(timeIntervalSince1970: 2_000))
            $0.description_p = "Smoke test failed"
            $0.runID = 41
            $0.url = "https://app.example.com"
            $0.runURL = "https://github.com/o/r/actions/runs/41"
        }
        let deployment = GRPCCoreService.deployment(message)
        #expect(deployment == CoreDeployment(id: 12, sha: "bbbbbbb222", ref: "v1.2.0", creator: "octocat",
                                             createdAt: Date(timeIntervalSince1970: 1_000), state: .failure,
                                             stateAt: Date(timeIntervalSince1970: 2_000), description: "Smoke test failed",
                                             runID: 41, url: URL(string: "https://app.example.com"),
                                             runURL: URL(string: "https://github.com/o/r/actions/runs/41")))
    }

    @Test func aDeploymentWithoutStatusOrRun() {
        let deployment = GRPCCoreService.deployment(.with { $0.id = 22; $0.sha = "ddddddd444"; $0.ref = "main"; $0.url = "javascript:alert(1)" })
        #expect(deployment.state == .unknown)
        #expect(deployment.stateAt == nil && deployment.createdAt == nil)
        #expect(deployment.runID == nil && deployment.runURL == nil)
        #expect(deployment.url == nil)
    }

    @Test func everyStateIsMapped() {
        let pairs: [(Runnir_Core_V1_DeploymentState, CoreDeploymentState)] = [
            (.unspecified, .unknown), (.success, .success), (.failure, .failure), (.error, .error),
            (.inProgress, .inProgress), (.queued, .queued), (.pending, .pending), (.inactive, .inactive),
        ]
        for (wire, state) in pairs {
            #expect(GRPCCoreService.deployment(.with { $0.state = wire }).state == state)
        }
    }
}

@MainActor
@Suite struct DeploymentHubTests {
    @Test func theHubAsksForTheWorkspacesRepository() async {
        let provider = FakeProvider()
        let hub = CoreHub(provider: provider)
        hub.startMonitoring()
        provider.ready()
        _ = await eventually { hub.status == .ready(version: "fake") }
        let workspaceID = UUID()
        hub.attach(windowID: UUID(), workspaceID: workspaceID, path: "/repo/deployments")
        #expect(await eventually { hub.session(for: workspaceID)?.phase == .ready })
        let latest = CoreDeployment(id: 1, sha: "a", ref: "main", creator: "", createdAt: nil, state: .success, stateAt: nil,
                                    description: "", runID: nil, url: nil, runURL: nil)
        provider.core.setDeployments(CoreDeployments(access: .ok, environments: [CoreEnvironmentDeployment(name: "production", latest: latest)],
                                                     moreEnvironments: false))
        provider.core.setDeploymentPage(CoreDeploymentPage(access: .ok, deployments: [latest], more: true), page: 2)
        let answer = await hub.deployments(workspaceID: workspaceID)
        #expect(answer.environments.map(\.name) == ["production"])
        let page = await hub.environmentDeployments(workspaceID: workspaceID, environment: "production", page: 2)
        #expect(page.deployments == [latest] && page.more)
        #expect(provider.core.deploymentPageCalls == ["production#2"])
    }

    @Test func aWorkspaceTheCoreDoesNotHoldIsUnavailable() async {
        let hub = CoreHub(provider: FakeProvider())
        let answer = await hub.deployments(workspaceID: UUID())
        #expect(answer.access == .unavailable && answer.environments.isEmpty)
    }
}

@Suite struct DeploymentTextTests {
    private func deployment(_ state: CoreDeploymentState = .success, sha: String = "abc1234567", ref: String = "main",
                            runID: Int64? = nil, runURL: URL? = nil) -> CoreDeployment {
        CoreDeployment(id: 1, sha: sha, ref: ref, creator: "octocat", createdAt: nil, state: state, stateAt: nil,
                       description: "", runID: runID, url: nil, runURL: runURL)
    }

    @Test func statesUseTheRunIcons() {
        #expect(DeploymentText.outcome(.success) == .succeeded)
        #expect(DeploymentText.outcome(.failure) == .failed)
        #expect(DeploymentText.outcome(.error) == .failed)
        #expect(DeploymentText.outcome(.inProgress) == .running)
        #expect(DeploymentText.outcome(.queued) == .queued)
        #expect(DeploymentText.outcome(.pending) == .queued)
        #expect(DeploymentText.outcome(.inactive) == .neutral)
        #expect(DeploymentText.outcome(.unknown) == .neutral)
    }

    @Test func statesHaveWords() {
        #expect(DeploymentText.label(.success) == "Deployed")
        #expect(DeploymentText.label(.inProgress) == "Deploying")
        #expect(DeploymentText.label(.inactive) == "Inactive")
        #expect(DeploymentText.label(.unknown) == "No status")
    }

    @Test func aCommitIsShortWithItsRef() {
        #expect(DeploymentText.commit(deployment()) == "abc1234 · main")
        #expect(DeploymentText.commit(deployment(ref: "")) == "abc1234")
    }

    @Test func aSavedRunOpensInRunnirAnotherOnGitHub() {
        let url = URL(string: "https://github.com/o/r/actions/runs/42")!
        #expect(DeploymentRunLink.resolve(deployment(runID: 42, runURL: url), savedRunIDs: [42]) == .inspector(42))
        #expect(DeploymentRunLink.resolve(deployment(runID: 42, runURL: url), savedRunIDs: [7]) == .github(url))
        #expect(DeploymentRunLink.resolve(deployment(), savedRunIDs: [42]) == nil)
    }
}

@MainActor
@Suite struct DeploymentsModelTests {
    private let latest = CoreDeployment(id: 1, sha: "a", ref: "main", creator: "", createdAt: nil, state: .success, stateAt: nil,
                                        description: "", runID: nil, url: nil, runURL: nil)

    private func page(_ ids: [Int64], more: Bool) -> CoreDeploymentPage {
        CoreDeploymentPage(access: .ok, deployments: ids.map {
            CoreDeployment(id: $0, sha: "s\($0)", ref: "main", creator: "", createdAt: nil, state: .success, stateAt: nil,
                           description: "", runID: nil, url: nil, runURL: nil)
        }, more: more)
    }

    @Test func environmentsLoad() async {
        let model = DeploymentsModel(read: {
            CoreDeployments(access: .ok, environments: [CoreEnvironmentDeployment(name: "production", latest: self.latest),
                                                        CoreEnvironmentDeployment(name: "preview", latest: nil)],
                            moreEnvironments: true)
        }, readPage: { _, _ in CoreDeploymentPage(access: .ok, deployments: [], more: false) })
        #expect(model.phase == .loading)
        await model.load()
        #expect(model.phase == .loaded)
        #expect(model.environments.map(\.name) == ["production", "preview"])
        #expect(model.moreEnvironments)
    }

    @Test func aRefusedReadSaysWhy() async {
        let model = DeploymentsModel(read: { CoreDeployments(access: .permissionMissing, environments: [], moreEnvironments: false) },
                                     readPage: { _, _ in CoreDeploymentPage(access: .ok, deployments: [], more: false) })
        await model.load()
        #expect(model.phase == .failed(.permissionMissing))
    }

    @Test func historyComesPageByPage() async {
        var asked: [String] = []
        let pages = [1: page([10, 9], more: true), 2: page([8], more: false)]
        let model = DeploymentsModel(read: { CoreDeployments(access: .ok, environments: [], moreEnvironments: false) },
                                     readPage: { environment, number in
                                         asked.append("\(environment)#\(number)")
                                         return pages[number]!
                                     })
        await model.open("production")
        #expect(model.selected == "production")
        #expect(model.history.map(\.id) == [10, 9] && model.moreHistory)
        await model.loadMore()
        #expect(model.history.map(\.id) == [10, 9, 8] && !model.moreHistory)
        #expect(asked == ["production#1", "production#2"])
        model.close()
        #expect(model.selected == nil && model.history.isEmpty)
    }

    @Test func anAnswerForAnEarlierOpeningIsDropped() async {
        final class Gate: @unchecked Sendable {
            var held: CheckedContinuation<Void, Never>?
            var asked: [String] = []
        }
        let gate = Gate()
        let model = DeploymentsModel(read: { CoreDeployments(access: .ok, environments: [], moreEnvironments: false) },
                                     readPage: { environment, number in
                                         gate.asked.append("\(environment)#\(number)")
                                         if gate.asked.count == 1 {
                                             await withCheckedContinuation { gate.held = $0 }
                                             return self.page([1], more: true)
                                         }
                                         return self.page([Int64(100 + gate.asked.count)], more: true)
                                     })
        let slow = Task { await model.open("production") }
        #expect(await eventually { gate.held != nil })
        model.close()
        await model.open("production")
        gate.held?.resume()
        await slow.value
        #expect(model.history.map(\.id) == [102])
        await model.loadMore()
        #expect(model.history.map(\.id) == [102, 103])
        #expect(gate.asked == ["production#1", "production#1", "production#2"])
    }

    @Test func aReloadReadsTheEnvironmentsAndTheOpenHistoryAgain() async {
        var access = CoreGitHubAccess.signedOut
        var asked: [String] = []
        let model = DeploymentsModel(read: {
            CoreDeployments(access: access, environments: access == .ok ? [CoreEnvironmentDeployment(name: "production", latest: self.latest)] : [],
                            moreEnvironments: false)
        }, readPage: { environment, number in
            asked.append("\(environment)#\(number)")
            return self.page([Int64(asked.count)], more: false)
        })
        await model.reload()
        #expect(model.phase == .failed(.signedOut))
        access = .ok
        await model.reload()
        #expect(model.phase == .loaded && model.environments.map(\.name) == ["production"])
        await model.open("production")
        await model.reload()
        #expect(model.selected == "production" && model.history.map(\.id) == [2])
        #expect(asked == ["production#1", "production#1"])
    }

    @Test func aFailedHistoryPageKeepsWhatWasRead() async {
        var fail = false
        let model = DeploymentsModel(read: { CoreDeployments(access: .ok, environments: [], moreEnvironments: false) },
                                     readPage: { _, number in
                                         fail ? CoreDeploymentPage(access: .unavailable, deployments: [], more: false) : self.page([Int64(number)], more: true)
                                     })
        await model.open("production")
        fail = true
        await model.loadMore()
        #expect(model.history.map(\.id) == [1])
        #expect(model.historyPhase == .failed(.unavailable))
        fail = false
        await model.loadMore()
        #expect(model.history.map(\.id) == [1, 2] && model.historyPhase == .loaded)
    }
}

@Suite struct DeploymentsSectionTests {
    @Test func theSectionIsBetweenRunsAndSecrets() {
        #expect(AppSection.sidebarSections == [.dashboard, .workflows, .runs, .deployments, .secrets, .workspace])
        #expect(AppSection.deployments.title == "Deployments")
        #expect(AppSection.deployments.usageEvent(workspaceTab: .editor) == .screenDeploymentsList)
    }

    @Test func readingDeploymentsIsNotAWrite() {
        #expect(!GitHubAccessHelp.Purpose.deployments.writes)
        #expect(GitHubAccessHelp.Purpose.run.writes && GitHubAccessHelp.Purpose.change.writes)
        #expect(!GitHubAccessHelp.Purpose.read.writes)
        let help = GitHubAccessHelp.forAccess(.signedOut, repository: "o/r", purpose: .deployments)
        #expect(help?.message == "Connect GitHub to see what is deployed for o/r.")
    }
}
