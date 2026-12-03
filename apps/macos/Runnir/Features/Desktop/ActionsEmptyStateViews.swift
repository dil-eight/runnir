import SwiftUI

/// What the empty screens of a repository can do, set once by the workspace
/// window so a list deep in a screen needs no plumbing. A nil action hides
/// its button.
struct WorkspaceActions {
    /// Opens the editor with the new-file question, whose template is a
    /// workflow with one job to run by hand.
    var createWorkflow: (() -> Void)?
    var openAnotherRepository: (() -> Void)?
    /// Opens the Run Locally review.
    var runLocally: (() -> Void)?
    /// Opens Run Workflow for GitHub.
    var runWorkflow: (() -> Void)?
    /// Reads the repository again.
    var tryAgain: (() -> Void)?
}

private struct WorkspaceActionsKey: EnvironmentKey {
    nonisolated(unsafe) static let defaultValue = WorkspaceActions()
}

extension EnvironmentValues {
    var workspaceActions: WorkspaceActions {
        get { self[WorkspaceActionsKey.self] }
        set { self[WorkspaceActionsKey.self] = newValue }
    }
}

/// The words and buttons for a repository that shows nothing: no workflows,
/// workflows that never ran, Actions turned off, a list GitHub would not
/// give. Access and network problems keep their own banners and never come
/// here. Every case says what is the matter and offers a next step.
struct ActionsEmptyState: View {
    let state: CoreActionsState
    /// Another CI the repository uses, named when it has no workflows.
    var otherCI: CoreOtherCI?
    @Environment(\.workspaceActions) private var actions

    /// What each state says.
    static func words(_ state: CoreActionsState) -> (title: LocalizedStringResource, detail: LocalizedStringResource, symbol: String)? {
        switch state {
        case .noWorkflows:
            ("This repository has no GitHub Actions workflows",
             "Runnir works with GitHub Actions. Create a workflow from a template, or open another repository.",
             "point.3.connected.trianglepath.dotted")
        case .noRuns:
            ("No runs yet",
             "This repository's workflows have not run yet. Try one on this Mac before you push, or start it on GitHub.",
             "play.circle")
        case .disabled:
            ("GitHub Actions is turned off for this repository",
             "Nothing runs on GitHub until an owner turns Actions on in the repository's settings (Settings › Actions › General). You can still run its workflows on this Mac.",
             "pause.circle")
        case .listFailed:
            ("GitHub did not return the workflows",
             "GitHub refused the list of this repository's workflows, although the runs could be read. Try again later; you can still run the workflows on this Mac.",
             "exclamationmark.triangle")
        case .unknown, .hasRuns:
            nil
        }
    }

    var body: some View {
        if let words = Self.words(state) {
            VStack(alignment: .leading, spacing: 12) {
                HStack(alignment: .top, spacing: 10) {
                    Image(systemName: words.symbol).font(.system(size: 16)).foregroundStyle(RunnirTheme.mutedForeground)
                    VStack(alignment: .leading, spacing: 5) {
                        Text(words.title).font(.system(size: 13, weight: .medium))
                        if state == .noWorkflows, let otherCI {
                            Text(OtherCIWords.sentence(otherCI)).font(.system(size: 12)).foregroundStyle(RunnirTheme.secondaryForeground)
                                .fixedSize(horizontal: false, vertical: true)
                        } else {
                            Text(words.detail).font(.system(size: 12)).foregroundStyle(RunnirTheme.secondaryForeground)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                    }
                }
                HStack(spacing: 8) { buttons }
            }
            .accessibilityIdentifier("actions-empty-\(String(describing: state))")
        }
    }

    @ViewBuilder private var buttons: some View {
        switch state {
        case .noWorkflows:
            button("Create Workflow...", primary: true, actions.createWorkflow)
            if let otherCI { OtherCISupportButton(ci: otherCI) }
            button("Open Another Repository...", primary: false, actions.openAnotherRepository)
        case .noRuns:
            button("Run Locally...", primary: true, actions.runLocally)
            button("Run Workflow...", primary: false, actions.runWorkflow)
        case .disabled:
            button("Run Locally...", primary: true, actions.runLocally)
            button("Open Another Repository...", primary: false, actions.openAnotherRepository)
        case .listFailed:
            button("Try Again", primary: true, actions.tryAgain)
            button("Run Locally...", primary: false, actions.runLocally)
        case .unknown, .hasRuns:
            EmptyView()
        }
    }

    @ViewBuilder private func button(_ title: LocalizedStringKey, primary: Bool, _ action: (() -> Void)?) -> some View {
        if let action {
            Button(title, action: action).buttonStyle(DesignButtonStyle(primary: primary))
        }
    }
}
