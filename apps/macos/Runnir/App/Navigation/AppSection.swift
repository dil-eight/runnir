import SwiftUI

enum AppSection: String, CaseIterable, Identifiable, Codable, Sendable {
    case dashboard
    case repositories
    case workflows
    case runs
    case secrets
    case artifacts
    case workspace

    var id: String { rawValue }

    /// Sections no longer reachable from the window; a saved window that was
    /// on one opens on Overview instead.
    static let retired: Set<AppSection> = [.repositories, .artifacts]

    var restored: AppSection { Self.retired.contains(self) ? .dashboard : self }
    static let sidebarSections: [AppSection] = [.dashboard, .workflows, .runs, .secrets, .workspace]

    var title: String {
        switch self {
        case .dashboard: String(localized: "Overview")
        case .repositories: String(localized: "Repositories")
        case .workflows: String(localized: "Workflows")
        case .runs: String(localized: "Runs")
        case .secrets: String(localized: "Secrets and Variables")
        case .artifacts: String(localized: "Artifacts")
        case .workspace: String(localized: "Workspace")
        }
    }

    var symbolName: String {
        switch self {
        case .dashboard: "rectangle.3.group"
        case .repositories: "shippingbox"
        case .workflows: "point.3.connected.trianglepath.dotted"
        case .runs: "play.circle"
        case .secrets: "key"
        case .artifacts: "archivebox"
        case .workspace: "folder"
        }
    }
}
