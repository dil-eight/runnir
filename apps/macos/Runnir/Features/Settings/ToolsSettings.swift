import SwiftUI

/// Settings > Tools (S12): what local runs use, as the Core finds it.
@MainActor
@Observable
final class ToolsSettingsModel {
    private(set) var readiness: CoreToolReadiness?
    private(set) var isChecking = false
    private(set) var unavailable = false
    @ObservationIgnored private let hub: CoreHub?

    init(hub: CoreHub?) { self.hub = hub }

    func check(refresh: Bool) async {
        guard !isChecking else { return }
        isChecking = true
        defer { isChecking = false }
        guard let hub, let readiness = await hub.toolReadiness(refresh: refresh) else {
            unavailable = true
            return
        }
        unavailable = false
        self.readiness = readiness
    }
}

struct ToolsSettingsSection: View {
    @State var model: ToolsSettingsModel

    var body: some View {
        Section {
            if let readiness = model.readiness {
                rows(readiness)
            } else if model.unavailable {
                Text("Runnir Core is not running, so tools can't be checked.").foregroundStyle(RunnirTheme.secondaryForeground)
            } else {
                HStack(spacing: 8) { ProgressView().controlSize(.small); Text("Checking tools...") }
            }
        } header: {
            HStack {
                Text("Tools")
                Spacer()
                Button(model.isChecking ? "Checking..." : "Recheck") { Task { await model.check(refresh: true) } }
                    .buttonStyle(DesignButtonStyle(compact: true)).disabled(model.isChecking)
            }
        } footer: {
            Label("Local runs use ions, which comes with Runnir. Runnir never installs tools by itself, starts an engine or switches your Docker context; Setup opens the vendor's official instructions.",
                  systemImage: "info.circle")
                .font(.system(size: 11)).foregroundStyle(RunnirTheme.secondaryForeground)
        }
        .task { await model.check(refresh: false) }
    }

    @ViewBuilder private func rows(_ readiness: CoreToolReadiness) -> some View {
        ToolReadinessRow(title: "ions", state: readiness.ions.state, detail: LocalRunText.tool(readiness.ions)) { EmptyView() }
        ToolReadinessRow(title: "Docker CLI", state: readiness.dockerCLI.state, detail: LocalRunText.tool(readiness.dockerCLI)) { EmptyView() }
        ToolReadinessRow(title: "Container engine", state: readiness.engine.state, detail: LocalRunText.engine(readiness.engine)) {
            EngineSetupButton(engine: readiness.engine) { Task { await model.check(refresh: true) } }
                .buttonStyle(DesignButtonStyle(compact: true))
        }
    }
}
