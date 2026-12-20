import AppKit
import SwiftUI

/// Settings › Runs: whether a waiting run asks githubstatus.com about
/// GitHub Actions (B36). Off by default; the Core never asks for an
/// Enterprise server.
enum RunWaitSettings {
    static let checkGitHubStatusKey = "runs.checkGitHubStatus"

    static func checkGitHubStatus(in defaults: UserDefaults = .standard) -> Bool {
        defaults.bool(forKey: checkGitHubStatusKey)
    }
}

/// Settings › Runs: the GitHub status check.
struct RunWaitSettingsSection: View {
    @AppStorage(RunWaitSettings.checkGitHubStatusKey) private var checkGitHubStatus = false

    var body: some View {
        Section("Waiting Runs") {
            Toggle(isOn: $checkGitHubStatus) {
                VStack(alignment: .leading, spacing: 2) {
                    Text("Check GitHub's status page when a run waits")
                    Text("While a run of a github.com repository waits, Runnir asks githubstatus.com at most every five minutes whether GitHub Actions has an incident. The request carries nothing of yours. Never for Enterprise servers. Off by default.")
                        .font(.system(size: 11)).foregroundStyle(RunnirTheme.secondaryForeground)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }.handPointer()
            .accessibilityIdentifier("check-github-status")
        }
    }
}
// MARK: Why a run waits

extension RunGraph {
    /// What a waiting node says in place of "waiting" (B36).
    static func waitReason(_ wait: CoreRunWait) -> String {
        switch wait.kind {
        case .concurrency: "group busy"
        case .approval: "needs approval"
        case .selfHosted: "self-hosted runner"
        case .notKnown, .incident: "not known"
        }
    }

    /// The line above the graph: why the whole run has not started.
    static func runWaitSentence(_ wait: CoreRunWait, now: Date = Date()) -> String {
        switch wait.kind {
        case .concurrency:
            return concurrencySentence(wait)
        case .incident:
            return "GitHub reports an incident with Actions: \(wait.incidentTitle.isEmpty ? "see githubstatus.com" : wait.incidentTitle)."
        default:
            if !wait.note.isEmpty { return wait.note }
            return "GitHub has not started this run\(minutes(wait.queuedSince, now: now)), and does not say why."
        }
    }

    static func concurrencySentence(_ wait: CoreRunWait) -> String {
        if !wait.unknown.isEmpty {
            return "Waiting for its concurrency group. The group reads \(wait.unknown.joined(separator: ", ")), which Runnir does not know."
        }
        if let holder = wait.holder {
            return "Waiting for run #\(holder.runNumber) (\(holder.workflow), \(holder.branch)), which holds the group \(wait.group)."
        }
        return wait.note.isEmpty ? "Waiting for the group \(wait.group)." : "Waiting for the group \(wait.group). \(wait.note)"
    }

    /// How often the reasons of a waiting run are asked for again.
    static let waitRefresh: Duration = .seconds(60)

    /// The run, or a job of it, has not started: its reasons may change
    /// with time alone.
    static func waits(run: CoreWorkflowRun, jobs: [CoreRunJob]?) -> Bool {
        guard run.outcome.isActive else { return false }
        return run.status != "in_progress" || (jobs ?? []).contains { $0.outcome == .queued }
    }

    /// A node of a run that goes on has a job not started yet: one of a
    /// matrix may wait while another runs or failed.
    static func stillWaits(_ node: Node, runActive: Bool) -> Bool {
        runActive && (node.jobs.isEmpty || node.jobs.contains { $0.outcome == .queued })
    }

    static func waitPanelTitle(job: String) -> String { "Why \(job) is waiting" }

    /// The panel's sentence under a waiting node.
    static func waitPanelSentence(_ wait: CoreRunWait, now: Date = Date()) -> String {
        switch wait.kind {
        case .concurrency:
            return concurrencySentence(wait)
        case .approval:
            if !wait.note.isEmpty { return wait.note }
            if wait.environments.isEmpty { return "It waits for an environment's approval." }
            return "It waits for approval to deploy to \(wait.environments.map(\.name).joined(separator: ", "))."
        case .selfHosted:
            return "Waiting for a runner with the labels \(wait.labels.joined(separator: ", ")): a self-hosted or larger runner. Runnir cannot see the runners of this repository."
        case .notKnown:
            if !wait.note.isEmpty { return wait.note }
            return "It has been queued\(minutes(wait.queuedSince, now: now)) on a GitHub-hosted runner, and GitHub does not say why. The account's limit of jobs at a time, or load on GitHub, can hold such a job."
        case .incident:
            return runWaitSentence(wait, now: now)
        }
    }

    /// The panel's last line: where its reason comes from.
    static func waitSource(_ wait: CoreRunWait, path: String, sha: String) -> String {
        wait.kind == .approval ? "From GitHub." : "Read from \(URL(fileURLWithPath: path).lastPathComponent) at \(sha.prefix(7))."
    }

    /// " for 12 minutes" since a time; empty without one or under a minute.
    static func minutes(_ since: Date?, now: Date = Date()) -> String {
        guard let since else { return "" }
        let count = Int(now.timeIntervalSince(since) / 60)
        switch count {
        case ..<1: return ""
        case 1: return " for 1 minute"
        default: return " for \(count) minutes"
        }
    }

    /// The holding run's page on GitHub, next to the run shown.
    static func holderURL(run: URL?, holderID: Int64) -> URL? {
        guard let run, let runs = run.pathComponents.lastIndex(of: "runs"),
              var components = URLComponents(url: run, resolvingAgainstBaseURL: false) else { return nil }
        components.path = "/" + run.pathComponents[1...runs].joined(separator: "/") + "/\(holderID)"
        components.query = nil
        components.fragment = nil
        return components.url
    }

    /// The link a wait offers: the holding run, or the incident.
    static func waitLink(_ wait: CoreRunWait, run: URL?) -> (title: String, url: URL)? {
        if let holder = wait.holder, let url = holderURL(run: run, holderID: holder.runID) {
            return ("Open run #\(holder.runNumber)", url)
        }
        if wait.kind == .incident, let url = wait.incidentURL {
            return ("Open the incident", url)
        }
        return nil
    }

    /// The user may approve one of the environments the job waits for.
    static func canApprove(_ wait: CoreRunWait) -> Bool {
        wait.kind == .approval && wait.environments.contains(where: \.canApprove)
    }

    static func reviewersLine(_ environment: CoreWaitEnvironment) -> String {
        if environment.canApprove { return "you can approve" }
        return environment.reviewers.isEmpty ? "you cannot approve" : "reviewers: \(environment.reviewers.joined(separator: ", "))"
    }
}

/// The line above the run graph: why the whole run has not started (B36).
struct RunWaitLine: View {
    let wait: CoreRunWait
    let run: CoreWorkflowRun
    @Environment(\.openURL) private var openURL

    var body: some View {
        HStack(spacing: 10) {
            Image(systemName: wait.kind == .incident ? "exclamationmark.triangle" : "hourglass")
                .foregroundStyle(RunnirTheme.secondaryForeground)
            Text(RunGraph.runWaitSentence(wait)).font(.system(size: 12))
                .fixedSize(horizontal: false, vertical: true).textSelection(.enabled)
            Spacer(minLength: 8)
            if let link = RunGraph.waitLink(wait, run: run.htmlURL) {
                Button(link.title) { openURL(link.url) }.buttonStyle(DesignButtonStyle())
            }
        }
        .padding(.horizontal, 14).padding(.vertical, 10)
        .background(RunnirTheme.surface, in: RoundedRectangle(cornerRadius: 8))
        .overlay(RoundedRectangle(cornerRadius: 8).stroke(RunnirTheme.border))
        .frame(maxWidth: 640, alignment: .leading)
    }
}

/// The evidence under a waiting job's sentence: the group and its holder,
/// the labels, the environments and who may approve them, and Approve…
/// when the user may.
struct WaitDetails: View {
    let wait: CoreRunWait
    let runURL: URL?
    let approve: (() -> Void)?
    @Environment(\.openURL) private var openURL

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if !wait.group.isEmpty { evidence("concurrency group", wait.group) }
            if let link = RunGraph.waitLink(wait, run: runURL) {
                Button(link.title) { openURL(link.url) }.buttonStyle(DesignButtonStyle())
            }
            if !wait.labels.isEmpty { evidence("runs-on", wait.labels.joined(separator: ", ")) }
            ForEach(wait.environments, id: \.name) { environment in
                HStack(spacing: 8) {
                    Text(environment.name).font(.system(size: 12, weight: .medium)).lineLimit(1)
                    Spacer(minLength: 8)
                    Text(RunGraph.reviewersLine(environment)).font(.system(size: 12)).foregroundStyle(RunnirTheme.secondaryForeground)
                }
                .padding(.horizontal, 10).padding(.vertical, 8)
                .background(RunnirTheme.editor, in: RoundedRectangle(cornerRadius: 6))
            }
            if let approve {
                Button("Approve…", action: approve).buttonStyle(DesignButtonStyle())
            }
        }
    }

    private func evidence(_ label: String, _ value: String) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(label).font(.system(size: 11, weight: .semibold)).foregroundStyle(RunnirTheme.mutedForeground)
            Text(value).font(.system(size: 12, design: .monospaced)).textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
        }
    }
}
