import Foundation
import Testing
@testable import Runnir

@MainActor
@Suite struct RunWaitTests {
    @Test func theCoresWaitsAreMapped() throws {
        let job = try #require(GRPCCoreService.map(Runnir_Core_V1_JobWait.with {
            $0.jobID = "stage"
            $0.kind = .approval
            $0.environments = [.with { $0.name = "staging"; $0.canApprove = true; $0.reviewers = ["octocat"] }]
            $0.queuedSince = .init(date: Date(timeIntervalSince1970: 100))
        }))
        #expect(job.jobID == "stage" && job.kind == .approval)
        #expect(job.environments == [CoreWaitEnvironment(name: "staging", canApprove: true, reviewers: ["octocat"])])
        #expect(job.queuedSince == Date(timeIntervalSince1970: 100))

        let held = try #require(GRPCCoreService.map(Runnir_Core_V1_RunWait.with {
            $0.kind = .concurrency
            $0.group = "deploy-push"
            $0.holderRunID = 812
            $0.holderRunNumber = 812
            $0.holderWorkflow = "Deploy"
            $0.holderBranch = "main"
        }))
        #expect(held.holder == CoreWaitHolder(runID: 812, runNumber: 812, workflow: "Deploy", branch: "main"))
        #expect(held.queuedSince == nil)

        let incident = try #require(GRPCCoreService.map(Runnir_Core_V1_RunWait.with {
            $0.kind = .incident
            $0.incidentTitle = "Delayed Actions jobs"
            $0.incidentURL = "https://stspg.io/actions"
        }))
        #expect(incident.holder == nil && incident.incidentURL == URL(string: "https://stspg.io/actions"))
        #expect(GRPCCoreService.map(Runnir_Core_V1_JobWait()) == nil, "a kind the app does not know is left out")
    }

    @Test func aWorkflowFindsTheWaitOfAJob() {
        let workflow = CoreRunWorkflow(access: .ok, path: ".github/workflows/deploy.yml", jobs: [], problem: "",
                                       waits: [CoreRunWait(jobID: "gpu", kind: .selfHosted, labels: ["self-hosted"])])
        #expect(workflow.wait(for: "gpu")?.kind == .selfHosted)
        #expect(workflow.wait(for: "build") == nil)
    }

    @Test func theStatusCheckIsOffUntilTurnedOn() throws {
        let defaults = try #require(UserDefaults(suiteName: "RunWaitTests-\(UUID().uuidString)"))
        #expect(!RunWaitSettings.checkGitHubStatus(in: defaults))
        defaults.set(true, forKey: RunWaitSettings.checkGitHubStatusKey)
        #expect(RunWaitSettings.checkGitHubStatus(in: defaults))
    }
}
