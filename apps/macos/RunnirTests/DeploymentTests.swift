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
