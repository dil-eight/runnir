import SwiftUI

/// The Deployments section: each environment on GitHub with its latest
/// deployment, and a click opens that environment's history.
struct DeploymentsView: View {
    let session: RepositorySession
    let hub: CoreHub
    let github: GitHubSession?
    /// Opens a saved run in Runnir's inspector.
    let showRun: (Int64) -> Void
    @State private var model: DeploymentsModel
    @Environment(\.openURL) private var openURL

    init(session: RepositorySession, hub: CoreHub, github: GitHubSession?, showRun: @escaping (Int64) -> Void) {
        self.session = session
        self.hub = hub
        self.github = github
        self.showRun = showRun
        let workspaceID = session.workspaceID
        _model = State(initialValue: DeploymentsModel(
            read: { await hub.deployments(workspaceID: workspaceID) },
            readPage: { await hub.environmentDeployments(workspaceID: workspaceID, environment: $0, page: $1) }))
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            if let environment = model.selected {
                history(environment)
            } else {
                environments
            }
        }
        .padding(24)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        // The repository opening in the Core (a restored window) and a new
        // sign-in or token read again, so neither ends on a stale notice.
        .task(id: "\(session.phase == .ready)|\(session.coreID ?? "")|\(hub.credentialGeneration)") { await model.reload() }
    }

    // MARK: Environments

    @ViewBuilder private var environments: some View {
        switch model.phase {
        case .loading:
            ProgressView().controlSize(.small)
        case .failed(let access):
            notice(access) { Task { await model.load() } }
        case .loaded:
            if model.environments.isEmpty {
                UnavailableFeature(title: "No deployments yet",
                                   detail: "GitHub has no environments for this repository. A workflow job with an environment creates one when it runs, and its deployments show here.",
                                   symbol: "server.rack")
            } else {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 0) {
                        ForEach(model.environments) { environment in
                            environmentRow(environment)
                            Divider()
                        }
                        if model.moreEnvironments {
                            Text("Showing the first 30 environments.")
                                .font(.system(size: 12)).foregroundStyle(RunnirTheme.secondaryForeground).padding(.top, 10)
                        }
                    }
                }
            }
        }
    }

    private func environmentRow(_ environment: CoreEnvironmentDeployment) -> some View {
        HStack(spacing: 10) {
            Button { Task { await model.open(environment.name) } } label: {
                HStack(spacing: 10) {
                    if let latest = environment.latest {
                        RunOutcomeIcon(outcome: DeploymentText.outcome(latest.state))
                    } else {
                        Image(systemName: "minus.circle").font(.system(size: 14)).foregroundStyle(RunnirTheme.mutedForeground)
                    }
                    VStack(alignment: .leading, spacing: 3) {
                        Text(environment.name).font(.system(size: 13, weight: .medium))
                        Text(environment.latest.map { summary($0) } ?? "Nothing deployed yet")
                            .font(.system(size: 12)).foregroundStyle(RunnirTheme.secondaryForeground)
                    }
                    Spacer(minLength: 0)
                    Image(systemName: "chevron.right").font(.system(size: 11)).foregroundStyle(RunnirTheme.mutedForeground)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.hit)
            if let latest = environment.latest { openRun(latest) }
        }
        .padding(.vertical, 9)
    }

    // MARK: History

    @ViewBuilder private func history(_ environment: String) -> some View {
        Button { model.close() } label: { Label("All Environments", systemImage: "chevron.left") }
            .buttonStyle(DesignButtonStyle())
        Text(environment).font(.system(size: 17, weight: .semibold))
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 0) {
                ForEach(model.history) { deployment in
                    deploymentRow(deployment)
                    Divider()
                }
                switch model.historyPhase {
                case .loading:
                    ProgressView().controlSize(.small).padding(.top, 10)
                case .failed(let access):
                    notice(access) { Task { await model.loadMore() } }.padding(.top, 10)
                case .loaded:
                    if model.history.isEmpty {
                        Text("Nothing deployed yet").font(.system(size: 12)).foregroundStyle(RunnirTheme.secondaryForeground)
                    } else if model.moreHistory {
                        Button("More") { Task { await model.loadMore() } }.buttonStyle(DesignButtonStyle()).padding(.top, 10)
                    }
                }
            }
        }
    }

    private func deploymentRow(_ deployment: CoreDeployment) -> some View {
        HStack(spacing: 10) {
            RunOutcomeIcon(outcome: DeploymentText.outcome(deployment.state))
            VStack(alignment: .leading, spacing: 3) {
                Text(DeploymentText.commit(deployment)).font(.system(size: 13, weight: .medium, design: .monospaced))
                Text(summary(deployment, commit: false)).font(.system(size: 12)).foregroundStyle(RunnirTheme.secondaryForeground)
                if !deployment.description.isEmpty {
                    Text(deployment.description).font(.system(size: 12)).foregroundStyle(RunnirTheme.secondaryForeground)
                }
            }
            Spacer(minLength: 0)
            openRun(deployment)
        }
        .padding(.vertical, 9)
    }

    // MARK: Parts

    /// "Deployed · abc1234 · main · by octocat · 5 minutes ago"; without the
    /// commit where the row already shows it.
    private func summary(_ deployment: CoreDeployment, commit: Bool = true) -> String {
        var parts = [DeploymentText.label(deployment.state)]
        if commit { parts.append(DeploymentText.commit(deployment)) }
        if !deployment.creator.isEmpty { parts.append("by \(deployment.creator)") }
        if let date = deployment.stateAt ?? deployment.createdAt { parts.append(date.formatted(.relative(presentation: .named))) }
        return parts.joined(separator: " · ")
    }

    @ViewBuilder private func openRun(_ deployment: CoreDeployment) -> some View {
        if let link = DeploymentRunLink.resolve(deployment, savedRunIDs: Set(session.runs.map(\.id))) {
            Button("Open Run") {
                switch link {
                case .inspector(let id): showRun(id)
                case .github(let url): openURL(url)
                }
            }
            .buttonStyle(DesignButtonStyle())
        }
    }

    private func notice(_ access: CoreGitHubAccess, retry: @escaping () -> Void) -> some View {
        let help = hub.accessHelp(access, workspaceID: session.workspaceID, purpose: .deployments, details: session.githubDetails)
            ?? GitHubAccessHelp(title: "GitHub could not be reached", message: "Check the connection and try again.", fix: .retry)
        return GitHubAccessNotice(help: help, style: .note, github: github, retry: retry)
    }
}
