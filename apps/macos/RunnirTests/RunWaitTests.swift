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

    private let now = Date(timeIntervalSince1970: 1_000_000)

    @Test func aWaitingNodeSaysWhy() {
        #expect(RunGraph.waitReason(CoreRunWait(kind: .concurrency)) == "group busy")
        #expect(RunGraph.waitReason(CoreRunWait(kind: .approval)) == "needs approval")
        #expect(RunGraph.waitReason(CoreRunWait(kind: .selfHosted)) == "self-hosted runner")
        #expect(RunGraph.waitReason(CoreRunWait(kind: .notKnown)) == "not known")
    }

    @Test func theRunLineNamesTheHolderOrWhatRunnirLacks() {
        let holder = CoreWaitHolder(runID: 812, runNumber: 812, workflow: "Deploy", branch: "main")
        #expect(RunGraph.runWaitSentence(CoreRunWait(kind: .concurrency, group: "deploy-push", holder: holder), now: now)
                == "Waiting for run #812 (Deploy, main), which holds the group deploy-push.")
        #expect(RunGraph.runWaitSentence(CoreRunWait(kind: .concurrency, group: "deploy-${{ vars.REGION }}", unknown: ["vars.REGION"]), now: now)
                == "Waiting for its concurrency group. The group reads vars.REGION, which Runnir does not know.")
        let lonely = CoreRunWait(kind: .concurrency, group: "lonely-push",
                                 note: "No run Runnir has read holds this group; it may be an older run or one of another workflow.")
        #expect(RunGraph.runWaitSentence(lonely, now: now)
                == "Waiting for the group lonely-push. No run Runnir has read holds this group; it may be an older run or one of another workflow.")
        #expect(RunGraph.runWaitSentence(CoreRunWait(kind: .incident, incidentTitle: "Delayed Actions jobs"), now: now)
                == "GitHub reports an incident with Actions: Delayed Actions jobs.")
        #expect(RunGraph.runWaitSentence(CoreRunWait(kind: .notKnown, queuedSince: now.addingTimeInterval(-12 * 60 - 5)), now: now)
                == "GitHub has not started this run for 12 minutes, and does not say why.")
    }

    @Test func thePanelSaysWhyAJobWaits() {
        #expect(RunGraph.waitPanelTitle(job: "gpu") == "Why gpu is waiting")
        #expect(RunGraph.waitPanelSentence(CoreRunWait(kind: .selfHosted, labels: ["self-hosted", "gpu"]), now: now)
                == "Waiting for a runner with the labels self-hosted, gpu: a self-hosted or larger runner. Runnir cannot see the runners of this repository.")
        let staging = CoreWaitEnvironment(name: "staging", canApprove: true, reviewers: ["octocat"])
        #expect(RunGraph.waitPanelSentence(CoreRunWait(kind: .approval, environments: [staging]), now: now)
                == "It waits for approval to deploy to staging.")
        #expect(RunGraph.waitPanelSentence(CoreRunWait(kind: .approval, note: "Runnir could not read from GitHub which environments wait for approval."), now: now)
                == "Runnir could not read from GitHub which environments wait for approval.")
        #expect(RunGraph.waitPanelSentence(CoreRunWait(kind: .notKnown, queuedSince: now.addingTimeInterval(-10 * 60)), now: now)
                == "It has been queued for 10 minutes on a GitHub-hosted runner, and GitHub does not say why. The account's limit of jobs at a time, or load on GitHub, can hold such a job.")
        #expect(RunGraph.waitSource(CoreRunWait(kind: .approval), path: ".github/workflows/deploy.yml", sha: "a3f9c21ffff") == "From GitHub.")
        #expect(RunGraph.waitSource(CoreRunWait(kind: .selfHosted), path: ".github/workflows/deploy.yml", sha: "a3f9c21ffff")
                == "Read from deploy.yml at a3f9c21.")
        #expect(RunGraph.canApprove(CoreRunWait(kind: .approval, environments: [staging])))
        #expect(!RunGraph.canApprove(CoreRunWait(kind: .approval, environments: [CoreWaitEnvironment(name: "production", canApprove: false, reviewers: ["Ops"])])))
        #expect(RunGraph.reviewersLine(staging) == "you can approve")
        #expect(RunGraph.reviewersLine(CoreWaitEnvironment(name: "production", canApprove: false, reviewers: ["Ops"])) == "reviewers: Ops")
    }

    @Test func theLineLinksTheHolderOrTheIncident() throws {
        let run = URL(string: "https://github.com/o/r/actions/runs/901")
        #expect(RunGraph.holderURL(run: run, holderID: 812) == URL(string: "https://github.com/o/r/actions/runs/812"))
        #expect(RunGraph.holderURL(run: URL(string: "https://github.com/o/r/actions/runs/901/attempts/2"), holderID: 812)
                == URL(string: "https://github.com/o/r/actions/runs/812"))
        let held = CoreRunWait(kind: .concurrency, holder: CoreWaitHolder(runID: 812, runNumber: 812, workflow: "Deploy", branch: "main"))
        let link = try #require(RunGraph.waitLink(held, run: run))
        #expect(link.title == "Open run #812" && link.url == URL(string: "https://github.com/o/r/actions/runs/812"))
        let incident = try #require(RunGraph.waitLink(CoreRunWait(kind: .incident, incidentURL: URL(string: "https://stspg.io/actions")), run: run))
        #expect(incident.title == "Open the incident")
        #expect(RunGraph.waitLink(CoreRunWait(kind: .notKnown), run: run) == nil)
    }

    private func workflowRun(status: String) -> CoreWorkflowRun {
        CoreWorkflowRun(id: 21, workflowID: 1, name: "CI", displayTitle: "Fix build", runNumber: 1482, event: "push",
                        status: status, conclusion: nil, branch: "main", headSHA: "a3f9c21ffff",
                        actor: "eugene", htmlURL: nil, createdAt: nil, updatedAt: nil, runAttempt: 1)
    }

    @Test func aWaitingRunIsAskedForAgainWithTime() {
        func job(_ status: String) -> CoreRunJob {
            CoreRunJob(id: 2, name: "deploy", status: status, conclusion: nil, startedAt: nil, completedAt: nil, htmlURL: nil, steps: [],
                       workflowJobID: "deploy")
        }
        #expect(RunGraph.waits(run: workflowRun(status: "queued"), jobs: nil))
        #expect(RunGraph.waits(run: workflowRun(status: "in_progress"), jobs: [job("in_progress"), job("queued")]))
        #expect(!RunGraph.waits(run: workflowRun(status: "in_progress"), jobs: [job("in_progress")]), "every job started")
        #expect(!RunGraph.waits(run: workflowRun(status: "completed"), jobs: nil), "a finished run waits for nothing")
    }

    @Test func aMatrixNodeWaitsWhileOneOfItsJobsWaits() {
        func job(_ id: Int64, _ status: String, _ conclusion: String? = nil) -> CoreRunJob {
            CoreRunJob(id: id, name: "deploy (\(id))", status: status, conclusion: conclusion, startedAt: nil, completedAt: nil,
                       htmlURL: nil, steps: [], workflowJobID: "deploy")
        }
        let running = RunGraph.Node(id: "deploy", name: "deploy", jobs: [job(1, "in_progress"), job(2, "waiting")])
        let failed = RunGraph.Node(id: "deploy", name: "deploy", jobs: [job(1, "completed", "failure"), job(2, "queued")])
        let started = RunGraph.Node(id: "deploy", name: "deploy", jobs: [job(1, "in_progress"), job(2, "completed", "success")])
        #expect(RunGraph.stillWaits(running, runActive: true))
        #expect(RunGraph.stillWaits(failed, runActive: true))
        #expect(RunGraph.stillWaits(RunGraph.Node(id: "deploy", name: "deploy", jobs: []), runActive: true), "no job yet")
        #expect(!RunGraph.stillWaits(started, runActive: true))
        #expect(!RunGraph.stillWaits(running, runActive: false), "a finished run waits for nothing")
    }

    @Test func theWaitsAreAskedForAgainWhenAJobStartsOrWaits() {
        let run = workflowRun(status: "in_progress")
        func job(_ status: String) -> CoreRunJob {
            CoreRunJob(id: 2, name: "deploy", status: status, conclusion: nil, startedAt: nil, completedAt: nil, htmlURL: nil, steps: [],
                       workflowJobID: "deploy")
        }
        let queued = RunGraph.workflowRequest(run: run, jobs: [job("queued")])
        #expect(RunGraph.workflowRequest(run: run, jobs: [job("waiting")]) != queued, "a job that waits for approval asks again")
        #expect(RunGraph.workflowRequest(run: run, jobs: [job("in_progress")]) != queued, "a job that starts asks again")
        #expect(RunGraph.workflowRequest(run: workflowRun(status: "queued"), jobs: []) != RunGraph.workflowRequest(run: run, jobs: []),
                "the run starting asks again")
    }
}
