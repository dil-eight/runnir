import AppKit
import Foundation

/// How a job of the Overview pipeline is started by hand.
enum ManualJobStart: Equatable {
    /// The run waits for the user to approve a deployment; approving it lets
    /// the same run go on.
    case approve(runID: Int64, runNumber: Int64)
    /// The job runs only in a run started by hand: a new run of the workflow
    /// on `ref`, with the inputs the job's if fixes.
    case dispatch(workflowID: Int64, ref: String, inputs: [String: String])

    /// Which start, if any, a job's ▶ offers. The latest run waiting for this
    /// job's deployment is approved. A job started by hand starts on the
    /// repository's default branch, whatever branch the latest run was on,
    /// so a ▶ never deploys a pull request's branch; while a run of the
    /// workflow started by hand is going, it offers none.
    static func of(_ job: CoreJob, matched: [CoreRunJob], run: CoreWorkflowRun?, workflowRuns: [CoreWorkflowRun],
                   workflow: CoreGitHubWorkflow?, defaultBranch: String?) -> ManualJobStart? {
        if let run, run.status == "waiting", matched.contains(where: { $0.status == "waiting" }) {
            return .approve(runID: run.id, runNumber: run.runNumber)
        }
        guard job.manual, let workflow, let defaultBranch, !defaultBranch.isEmpty,
              !workflowRuns.contains(where: { $0.event == "workflow_dispatch" && $0.status != "completed" }) else { return nil }
        return .dispatch(workflowID: workflow.id, ref: defaultBranch, inputs: job.manualInputs)
    }

    func buttonHelp(jobName: String) -> String {
        switch self {
        case .approve: String(localized: "Approve the deployment so \(jobName) runs")
        case .dispatch(_, let ref, _): String(localized: "Start \(jobName) on \(ref)")
        }
    }

    /// The inputs as the confirmation names them: "environment: production".
    static func describe(_ inputs: [String: String]) -> String {
        inputs.sorted { $0.key < $1.key }.map { "\($0.key): \($0.value)" }.joined(separator: ", ")
    }
}

/// Starts a manual job after the user confirms, and says what happened.
@MainActor
enum ManualJobRunner {
    /// Asks the question of a confirmation; true to go on.
    typealias Ask = @MainActor (_ title: LocalizedStringResource, _ detail: LocalizedStringResource, _ button: LocalizedStringResource) async -> Bool

    static func start(_ start: ManualJobStart, jobName: String, workflowName: String, workspaceID: UUID, hub: CoreHub,
                      ask: Ask,
                      confirmOwner: @MainActor (String) async -> OwnerConfirmation = { await OwnerConfirmation.ifEnabled(reason: $0) }) async -> String? {
        switch start {
        case .dispatch(let workflowID, let ref, let inputs):
            let values = ManualJobStart.describe(inputs)
            let detail: LocalizedStringResource = inputs.isEmpty
                ? "\(jobName) runs in a new run of \(workflowName). Other inputs keep their defaults."
                : "\(jobName) runs in a new run of \(workflowName) with \(values). Other inputs keep their defaults."
            guard await ask("Run \(workflowName) on \(ref)?", detail, "Run") else { return nil }
            switch await confirmOwner("start \u{201C}\(workflowName)\u{201D} on \(ref)") {
            case .confirmed: break
            case .declined: return nil
            case .unavailable(let reason): return String(localized: "Not started: manual runs are set to be confirmed with Touch ID, but this Mac can't ask. \(reason)")
            }
            let prepared = await hub.prepareDispatch(workspaceID: workspaceID, workflowID: workflowID, ref: ref, inputs: inputs)
            if prepared.access != .ok { return String(localized: "Not started. ") + DispatchFormModel.describe(prepared.access) }
            if !prepared.problems.isEmpty { return String(localized: "Not started: ") + prepared.problems.joined(separator: " ") }
            guard let dispatchID = prepared.dispatchID else { return String(localized: "Not started.") }
            let known = await hub.knownRunIDs(.workspace(workspaceID))
            guard let result = await hub.confirmDispatch(workspaceID: workspaceID, dispatchID: dispatchID) else {
                // A call that timed out may have reached GitHub.
                return "Runnir could not confirm that \(workflowName) started: the confirmation expired or Runnir Core did not answer. "
                    + "Check Runs before trying again."
            }
            if let rejection = result.rejection { return String(localized: "GitHub refused to start \(workflowName): \(rejection)") }
            guard result.access == .ok, let dispatchedAt = result.dispatchedAt else {
                return DispatchFormModel.describe(result.access) + " \(workflowName) may not have started; check Runs before trying again."
            }
            // The ▶ waits for the new run, so it is not pressed twice for one deployment.
            if let run = await hub.locateDispatchedRun(workspaceID: workspaceID, workflowID: workflowID, ref: ref, dispatchedAt: dispatchedAt,
                                                       knownRunIDs: known, reportedRunID: result.runID) {
                return inputs.isEmpty
                    ? String(localized: "Started \(workflowName) on \(ref): run #\(run.runNumber).")
                    : String(localized: "Started \(workflowName) on \(ref) with \(values): run #\(run.runNumber).")
            }
            return inputs.isEmpty
                ? String(localized: "Started \(workflowName) on \(ref). The run has not shown up yet; check Runs before starting it again.")
                : String(localized: "Started \(workflowName) on \(ref) with \(values). The run has not shown up yet; check Runs before starting it again.")
        case .approve(let runID, let runNumber):
            let prepared = await hub.prepareRunAction(workspaceID: workspaceID, runID: runID, action: .approveDeployments)
            if prepared.access != .ok { return RunActionModel.describe(prepared.access) }
            if !prepared.problems.isEmpty { return prepared.problems.joined(separator: " ") }
            guard let actionID = prepared.actionID else { return String(localized: "Not approved.") }
            let environments = ListFormatter.localizedString(byJoining: prepared.environments)
            guard await ask("Approve the deployment to \(environments)?",
                      "Run #\(runNumber) of \(workflowName) waits for it; \(jobName) and the jobs after it go on.", "Approve") else { return nil }
            guard let result = await hub.confirmRunAction(workspaceID: workspaceID, actionID: actionID) else {
                return "Runnir could not confirm the approval: the confirmation expired or Runnir Core did not answer. "
                    + "Check run #\(runNumber) before trying again."
            }
            if let rejection = result.rejection { return String(localized: "GitHub refused the approval: \(rejection)") }
            if result.access != .ok { return RunActionModel.describe(result.access) }
            await hub.loadGitHubActivity(workspaceID: workspaceID)
            return String(localized: "Approved the deployment to \(environments); run #\(String(runNumber)) goes on.")
        }
    }

    /// Asks in Runnir's own dialog: Cancel, then the action, which Return takes.
    static func ask(_ asker: DialogAsker, _ title: LocalizedStringResource, _ detail: LocalizedStringResource, _ button: LocalizedStringResource) async -> Bool {
        await asker.ask(DialogAsker.Question(title: title, message: detail,
                                             choices: [DialogChoice(title: "Cancel"), DialogChoice(title: button, kind: .action)], cancel: 0)) == 1
    }
}
