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
