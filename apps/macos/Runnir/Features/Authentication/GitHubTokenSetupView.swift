import AppKit
import SwiftUI

/// The words for a right in the checklist. The Core owns the list and sends
/// English text; the app translates it by the right's key, and shows the
/// Core's text for a key it does not know yet. GitHub's own names (the title
/// and the level) stay as GitHub's token form words them, so the user finds
/// them on the page.
enum GitHubRequirementText {
    static func why(_ requirement: CoreGitHubRequirement) -> String {
        switch requirement.key {
        case "actions": String(localized: "Read workflows, runs and logs, and start, cancel and re-run them.")
        case "contents": String(localized: "Read branches and workflow files.")
        case "pull_requests": String(localized: "Show pull requests and the runs they started.")
        case "deployments": String(localized: "Show what is deployed in each environment.")
        case "repo": String(localized: "Read Actions in public and private repositories, and start, cancel and re-run workflows.")
        default: requirement.why
        }
    }

    static func breaks(_ requirement: CoreGitHubRequirement) -> String {
        switch requirement.key {
        case "actions": String(localized: "Workflows, runs and logs are not shown, and nothing can be started, cancelled or re-run.")
        case "contents": String(localized: "Branches and workflow files cannot be read, so workflows cannot be listed or started.")
        case "pull_requests": String(localized: "Pull requests and their runs are not shown.")
        case "deployments": String(localized: "What is deployed in each environment is not shown.")
        case "repo": String(localized: "Actions in private repositories cannot be read, and workflows cannot be started, cancelled or re-run.")
        default: requirement.breaks
        }
    }

    /// What to say of a right the token has only in part: the Core's detail
    /// is English, so the cases that matter are worded here.
    static func note(_ item: CoreGitHubTokenCheck.Item, requirement: CoreGitHubRequirement) -> String? {
        switch item.state {
        case .passed: nil
        case .missing: breaks(requirement)
        case .unknown:
            if requirement.access == .write {
                String(localized: "GitHub shows write access only when a change is tried. Choose \(requirement.title): \(requirement.accessTitle).")
            } else {
                String(localized: "GitHub did not say.")
            }
        }
    }
}

/// Creating a token without reading a list of rights: one button that opens
/// GitHub's form with the name, description and rights filled in, and the
/// checklist of what to leave ticked. Once a token is checked, the same rows
/// carry a mark each.
struct GitHubTokenSetupView: View {
    let setup: CoreGitHubTokenSetup?
    let check: CoreGitHubTokenCheck?
    @Environment(\.openURL) private var openURL

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            if let setup {
                VStack(alignment: .leading, spacing: 6) {
                    Button("Create Token on GitHub...") { openURL(setup.url) }
                        .buttonStyle(DesignButtonStyle(primary: check?.suitable != true))
                        .accessibilityIdentifier("create-token")
                    Text(intro(setup)).font(.system(size: 11)).foregroundStyle(RunnirTheme.secondaryForeground)
                        .fixedSize(horizontal: false, vertical: true)
                    if let reason = reason(setup.reason) {
                        Label(reason, systemImage: "info.circle").font(.system(size: 11)).foregroundStyle(RunnirTheme.secondaryForeground)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
            }
            if let check {
                GitHubTokenCheckView(check: check)
            }
            if check?.access != .ok, let setup {
                VStack(alignment: .leading, spacing: 8) {
                    Text(setup.kind == .classic ? "Scope the token needs" : "Permissions the token needs")
                        .font(.system(size: 12, weight: .semibold))
                    ForEach(setup.requirements) { requirement in
                        GitHubRequirementRow(requirement: requirement, state: nil, note: GitHubRequirementText.why(requirement))
                    }
                }
                .padding(12)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(RunnirTheme.surface, in: RoundedRectangle(cornerRadius: 6))
            }
        }
    }

    private func intro(_ setup: CoreGitHubTokenSetup) -> String {
        setup.kind == .classic
            ? String(localized: "GitHub's form opens with the scope filled in. Create the token, then paste it below.")
            : String(localized: "GitHub's form opens with the name and permissions filled in. Choose the repositories Runnir may use, create the token, then paste it below.")
    }

    private func reason(_ reason: CoreGitHubTokenSetup.Reason) -> String? {
        switch reason {
        case .none: nil
        case .serverTooOld: String(localized: "This server is older than GitHub Enterprise Server 3.21, which has no pre-filled form for fine-grained tokens. Use a classic token.")
        case .versionUnknown: String(localized: "Runnir could not read this server's version, so it offers a classic token, which every version has.")
        }
    }
}

/// One right: its GitHub name and level, a copy button for the name, and a
/// line under it (why Runnir needs it, or what breaks without it).
struct GitHubRequirementRow: View {
    let requirement: CoreGitHubRequirement
    /// The mark of a checked token; nil before one is pasted.
    let state: CoreGitHubTokenCheck.State?
    let note: String?
    @State private var copied = false

    var body: some View {
        HStack(alignment: .top, spacing: 8) {
            if let state {
                Image(systemName: Self.symbol(state)).foregroundStyle(Self.tint(state)).padding(.top, 1)
                    .accessibilityLabel(Self.label(state))
            }
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    Text(verbatim: requirement.title).font(.system(size: 12, weight: .medium))
                    if !requirement.accessTitle.isEmpty {
                        Text(verbatim: requirement.accessTitle).font(.system(size: 11)).foregroundStyle(RunnirTheme.secondaryForeground)
                    }
                    Button { copy() } label: {
                        Image(systemName: copied ? "checkmark" : "doc.on.doc").font(.system(size: 10))
                    }
                    .buttonStyle(.plain).pointerStyle(.link)
                    .help("Copy the name")
                    .accessibilityLabel("Copy the name")
                }
                if let note {
                    Text(verbatim: note).font(.system(size: 11)).foregroundStyle(RunnirTheme.secondaryForeground)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
    }

    private func copy() {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(requirement.title, forType: .string)
        copied = true
        Task {
            try? await Task.sleep(for: .seconds(2))
            copied = false
        }
    }

    static func symbol(_ state: CoreGitHubTokenCheck.State) -> String {
        switch state {
        case .passed: "checkmark.circle.fill"
        case .missing: "xmark.circle.fill"
        case .unknown: "questionmark.circle"
        }
    }

    static func tint(_ state: CoreGitHubTokenCheck.State) -> Color {
        switch state {
        case .passed: RunnirTheme.success
        case .missing: RunnirTheme.destructive
        case .unknown: RunnirTheme.secondaryForeground
        }
    }

    static func label(_ state: CoreGitHubTokenCheck.State) -> String {
        switch state {
        case .passed: String(localized: "Has it")
        case .missing: String(localized: "Missing")
        case .unknown: String(localized: "Not known yet")
        }
    }
}
