import ServiceManagement
import SwiftUI

/// What macOS says about Runnir as a login item.
enum LoginItemStatus: Equatable, Sendable {
    case enabled, disabled
    /// Registered, but the user has not allowed it in System Settings.
    case needsApproval
    /// macOS cannot register this copy of the app (not in a folder it accepts, say).
    case unavailable
}

/// The login item of this app; the live one is `SMAppService.mainApp`.
@MainActor
protocol LoginItemControlling {
    var status: LoginItemStatus { get }
    func register() throws
    func unregister() throws
}

@MainActor
struct SystemLoginItem: LoginItemControlling {
    var status: LoginItemStatus {
        switch SMAppService.mainApp.status {
        case .enabled: .enabled
        case .notRegistered: .disabled
        case .requiresApproval: .needsApproval
        case .notFound: .unavailable
        @unknown default: .unavailable
        }
    }

    func register() throws { try SMAppService.mainApp.register() }
    func unregister() throws { try SMAppService.mainApp.unregister() }
}

/// Starting Runnir when the user logs in to the Mac, so that watching pull
/// requests and notifications work after a restart without opening the app
/// by hand. On by default: the first launch of a build that can do it turns
/// it on once; from then on the Settings switch is the user's, and a switch
/// turned off stays off.
@MainActor
@Observable
final class LaunchAtLogin {
    /// Set once the default was applied (or the user chose), so it is never applied again.
    static let decidedKey = "startup.launchAtLogin.decided"

    private(set) var status: LoginItemStatus
    private(set) var error: String?
    @ObservationIgnored private let item: LoginItemControlling
    @ObservationIgnored private let defaults: UserDefaults

    init(item: LoginItemControlling = SystemLoginItem(), defaults: UserDefaults = .standard) {
        self.item = item
        self.defaults = defaults
        status = item.status
    }

    /// Whether Runnir starts at login: registered, allowed or still waiting for the allowance.
    var isOn: Bool { status == .enabled || status == .needsApproval }

    /// Dev builds are run from a build folder and must not start at login.
    static func appliesDefault(to build: RunnirBuild) -> Bool { build != .dev }

    /// Turns the default on at the first launch; later launches leave the user's choice alone.
    func applyDefaultAtLaunch(build: RunnirBuild = .current) {
        guard Self.appliesDefault(to: build), !defaults.bool(forKey: Self.decidedKey) else { return }
        // A login item the user or macOS already has is a choice made.
        if status == .disabled {
            do { try item.register() } catch {
                // Not decided: the next launch tries again.
                refresh()
                self.error = "Runnir could not be added to the login items. \(error.localizedDescription)"
                return
            }
        }
        defaults.set(true, forKey: Self.decidedKey)
        refresh()
    }

    /// The Settings switch.
    func setOn(_ on: Bool) {
        defaults.set(true, forKey: Self.decidedKey)
        error = nil
        do {
            if on { try item.register() } else { try item.unregister() }
        } catch {
            self.error = "macOS did not \(on ? "add Runnir to" : "remove Runnir from") the login items. \(error.localizedDescription)"
        }
        refresh()
    }

    /// Reads what macOS says now, after a change made in System Settings.
    func refresh() { status = item.status }

    static func openSystemSettings() { SMAppService.openSystemSettingsLoginItems() }
}

/// Settings › Account › Startup.
struct LaunchAtLoginSettingsSection: View {
    let launch: LaunchAtLogin

    var body: some View {
        Section("Startup") {
            Toggle(isOn: Binding(get: { launch.isOn }, set: { launch.setOn($0) })) {
                VStack(alignment: .leading, spacing: 2) {
                    Text("Open Runnir at login")
                    Text("Starts Runnir when you log in to this Mac, so pull request checks and notifications keep working after a restart. On by default.")
                        .font(.system(size: 11)).foregroundStyle(RunnirTheme.secondaryForeground)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            .handPointer()
            .disabled(launch.status == .unavailable)
            .accessibilityIdentifier("launch-at-login")
            if launch.status == .needsApproval {
                HStack(alignment: .firstTextBaseline) {
                    Label("macOS is waiting for you to allow Runnir in Login Items.", systemImage: "exclamationmark.triangle")
                        .font(.system(size: 11)).foregroundStyle(RunnirTheme.warning)
                        .fixedSize(horizontal: false, vertical: true)
                    Spacer()
                    Button("Open System Settings") { LaunchAtLogin.openSystemSettings() }
                }
            } else if launch.status == .unavailable {
                Label("macOS cannot add this copy of Runnir to the login items. Move it to the Applications folder.",
                      systemImage: "exclamationmark.triangle")
                    .font(.system(size: 11)).foregroundStyle(RunnirTheme.warning)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if let error = launch.error {
                Label(error, systemImage: "exclamationmark.triangle").font(.system(size: 11)).foregroundStyle(RunnirTheme.warning)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .onAppear { launch.refresh() }
    }
}
