import Foundation
import Observation
import SwiftUI

/// Which workspaces have shown, and had closed, the card that points at
/// Run Locally. One card per workspace, once: closing it, or using its
/// button, ends it for that workspace for good.
@MainActor
@Observable
final class LocalRunIntro {
    static let defaultsKey = "localRunIntroSeen"
    private let defaults: UserDefaults
    private(set) var seen: Set<UUID>

    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
        seen = Set((defaults.stringArray(forKey: Self.defaultsKey) ?? []).compactMap(UUID.init(uuidString:)))
    }

    func isShown(for workspaceID: UUID) -> Bool { !seen.contains(workspaceID) }

    func dismiss(_ workspaceID: UUID) {
        guard seen.insert(workspaceID).inserted else { return }
        defaults.set(seen.map(\.uuidString).sorted(), forKey: Self.defaultsKey)
    }

    /// Workspaces the user removed need no memory.
    func forget(_ workspaceID: UUID) {
        guard seen.remove(workspaceID) != nil else { return }
        defaults.set(seen.map(\.uuidString).sorted(), forKey: Self.defaultsKey)
    }
}

/// Counts the first workspace the app ever opened, once per install, at the
/// Usage analytics level: the first step of the activation funnel. Marked
/// only when the count was handed over, so an answer to the consent question
/// given later still gets its first workspace counted.
struct FirstWorkspaceMark {
    static let defaultsKey = "analyticsFirstWorkspaceCounted"
    var defaults: UserDefaults = .standard

    func shouldCount(level: CoreAnalyticsLevel?) -> Bool {
        level == .full && !defaults.bool(forKey: Self.defaultsKey)
    }

    func counted() { defaults.set(true, forKey: Self.defaultsKey) }
}

/// The card on a workspace's first Overview: one sentence of what Run
/// Locally is for, and the button. Not a tour.
struct LocalRunIntroCard: View {
    let run: () -> Void
    let close: () -> Void

    var body: some View {
        HStack(alignment: .center, spacing: 14) {
            Image(systemName: "laptopcomputer").font(.system(size: 18)).foregroundStyle(RunnirTheme.secondaryForeground)
            Text("Check your workflow on your Mac before you push, and don't spend Actions minutes.")
                .font(.system(size: 13, weight: .medium)).fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 8)
            Button("Run Locally...", action: run).buttonStyle(DesignButtonStyle(primary: true))
            Button(action: close) { Image(systemName: "xmark").font(.system(size: 11)) }
                .buttonStyle(.plain).pointerStyle(.link)
                .help("Dismiss")
                .accessibilityLabel("Dismiss")
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(RunnirTheme.surface, in: RoundedRectangle(cornerRadius: 8))
        .overlay(RoundedRectangle(cornerRadius: 8).stroke(RunnirTheme.border))
        .accessibilityIdentifier("local-run-intro")
    }
}
