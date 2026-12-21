import SwiftUI

/// The Local run tab's list of a workspace's local runs (B43), and the past
/// run chosen in it. The workspace's current run stays the hub's: a past
/// run is read apart, never replaces it and never notifies.
@MainActor
@Observable
final class LocalRunHistoryModel {
    static let goneNote = "Runnir keeps the output of the last 20 local runs until Runnir Core restarts."

    private(set) var runs: [CoreListedLocalRun] = []
    /// The past run chosen; nil shows the workspace's current run.
    private(set) var chosenID: String?
    /// The chosen run, read from the Core while it holds its output.
    private(set) var viewed: LocalRunModel?
    private(set) var isLoading = false
    @ObservationIgnored private var generation = 0
    /// The current run's id when the list was last refreshed; nil before.
    @ObservationIgnored private var seenCurrent: String??

    /// The chosen run when its output is gone: shown as a summary.
    var summary: CoreListedLocalRun? {
        guard let chosenID, viewed == nil, !isLoading else { return nil }
        return runs.first { $0.executionID == chosenID }
    }

    func load(hub: CoreHub?, workspaceID: UUID) async {
        guard let listed = await hub?.listLocalRuns(workspaceID: workspaceID) else { return }
        runs = listed
    }

    /// Reloads the list when the current run changes or the Core opens the
    /// repository. A run started since the last refresh is shown; with no
    /// current run the newest is; a run chosen before the list could be read
    /// is read again.
    func refresh(current: LocalRunModel?, hub: CoreHub?, workspaceID: UUID) async {
        let started = seenCurrent != nil && current != nil && seenCurrent! != current?.executionID
        seenCurrent = .some(current?.executionID)
        await load(hub: hub, workspaceID: workspaceID)
        if let current, started, !current.isFinished, chosenID != nil, chosenID != current.executionID {
            await choose(nil, current: current, hub: hub, workspaceID: workspaceID)
        } else if current == nil, chosenID == nil, let newest = runs.first {
            await choose(newest.executionID, current: nil, hub: hub, workspaceID: workspaceID)
        } else if let chosenID, viewed == nil, !isLoading, runs.contains(where: { $0.executionID == chosenID && $0.outputKept }) {
            await choose(chosenID, current: current, hub: hub, workspaceID: workspaceID)
        }
    }

    /// Shows a run: the current run's id, or nil, goes back to it.
    func choose(_ id: String?, current: LocalRunModel?, hub: CoreHub?, workspaceID: UUID) async {
        generation += 1
        let mine = generation
        viewed?.stopFollowing()
        viewed = nil
        guard let id, id != current?.executionID else {
            chosenID = nil
            isLoading = false
            return
        }
        chosenID = id
        isLoading = true
        defer { if mine == generation { isLoading = false } }
        if !runs.contains(where: { $0.executionID == id }) { await load(hub: hub, workspaceID: workspaceID) }
        guard mine == generation, let hub, runs.first(where: { $0.executionID == id })?.outputKept == true,
              let output = try? await hub.localRunOutput(executionID: id, after: 0), mine == generation else { return }
        let model = LocalRunModel(executionID: id, workspaceID: workspaceID, plan: output.plan, startedBy: output.startedBy)
        model.apply(output)
        model.follow(hub: hub)
        viewed = model
    }

    /// "Push to main · failed · 2 hours ago", for the picker.
    static func title(_ run: CoreListedLocalRun, now: Date = Date()) -> String {
        let name = run.scenario.isEmpty ? "Local run" : run.scenario
        let when = run.startedAt.map { $0.formatted(.relative(presentation: .named, unitsStyle: .wide)) }
        return [name, run.state.capitalized, when].compactMap { $0 }.joined(separator: " · ")
    }
}

/// A past local run whose output Runnir Core no longer holds.
struct LocalRunSummaryView: View {
    let run: CoreListedLocalRun

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(run.scenario.isEmpty ? "Local run" : run.scenario).font(.system(size: 15, weight: .semibold))
            if !run.workflowPaths.isEmpty {
                Text(run.workflowPaths.joined(separator: ", ")).font(.system(size: 12, design: .monospaced))
            }
            Text(run.state.capitalized)
            if let started = run.startedAt {
                Text("Started \(started.formatted(date: .abbreviated, time: .shortened))")
            }
            if let finished = run.finishedAt {
                Text("Finished \(finished.formatted(date: .abbreviated, time: .shortened))")
            }
            if !run.message.isEmpty { Text(run.message).foregroundStyle(RunnirTheme.secondaryForeground) }
            Text(LocalRunHistoryModel.goneNote).foregroundStyle(RunnirTheme.secondaryForeground).padding(.top, 6)
            Spacer(minLength: 0)
        }
        .font(.system(size: 13))
        .padding(24)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }
}
