import AppKit
import SwiftUI
import Observation

@MainActor
protocol WorkspaceWindowManaging: AnyObject {
    var record: WorkspaceWindowRecord { get set }
    var grant: (any RepositoryGranting)? { get }
    var window: NSWindow? { get }
    func attach(record: WorkspaceWindowRecord, workspace: WorkspaceRecord, grant: any RepositoryGranting)
    func showWindow(_ sender: Any?)
    func showSwitcher()
    /// Shows where a search result leads, in this window.
    func navigate(to destination: SearchDestination)
    /// What has edits not saved: the workflow file in the editor and
    /// Secrets and Variables; empty when nothing does.
    var unsavedNames: [String] { get }
    /// Saves those edits; false when any could not be saved.
    func saveUnsavedChanges() async -> Bool
    /// Minimized into the Dock.
    var isMinimized: Bool { get }
    /// Brings the window back from the Dock, in front.
    func restoreFromDock()
}

extension WorkspaceWindowManaging {
    func showSwitcher() {}
    func navigate(to destination: SearchDestination) {}
    var unsavedNames: [String] { [] }
    func saveUnsavedChanges() async -> Bool { true }
    var isMinimized: Bool { window?.isMiniaturized ?? false }
    func restoreFromDock() {
        window?.deminiaturize(nil)
        window?.makeKeyAndOrderFront(nil)
    }
}

/// macOS refused a folder's bookmark, told apart from a folder Runnir
/// cannot read (B51).
private struct FolderBookmarkRefused: Error {
    let reason: String
}

@MainActor
@Observable
final class DesktopCoordinator {
    private(set) var snapshot = DesktopSnapshot()
    private(set) var isLoading = true
    /// What the Workspace Manager says, the workspace whose folder it offers
    /// to locate again, and whether it offers Quit and Reopen (B51).
    struct Notice: Equatable {
        let text: String
        var locate: UUID?
        var reopens = false
    }
    private(set) var notice: Notice?
    /// A change an MCP client asks for, waiting for Save in a workspace window.
    var mcpPrompt: McpValuesPrompt?
    /// A run of macOS jobs without the sandbox an MCP client asks for,
    /// waiting for Run in a workspace window.
    var mcpRunPrompt: McpUnsandboxedPrompt?
    @ObservationIgnored private var mcpHandler: McpRequestHandler?
    /// The notice's text. Setting it replaces the notice, Locate included.
    var message: String? {
        get { notice?.text }
        set { notice = newValue.map { Notice(text: $0) } }
    }
    private(set) var persistenceBlocked = false
    @ObservationIgnored private var store: (any DesktopStateStoring)?
    @ObservationIgnored private var manager: NSWindow?
    @ObservationIgnored private var pullRequestsWindow: NSWindow?
    /// Settings, shown over one window at a time: opening them in another
    /// window closes them in the first.
    private(set) var settings: SettingsPresentation?
    /// The section Settings open at, the one shown last.
    @ObservationIgnored private var lastSettingsSection: SettingsSection = .account
    /// The Workspace Manager's id among windows that can show Settings.
    static let managerWindowID = UUID()

    /// Shows Settings over a window, at a section or the one shown last.
    func showSettings(in windowID: UUID, section: SettingsSection? = nil, item: String? = nil) {
        let section = section ?? settings?.section ?? lastSettingsSection
        lastSettingsSection = section
        if settings?.section != section || settings?.windowID != windowID { core?.recordUsage(section.usageEvent) }
        settings = SettingsPresentation(windowID: windowID, section: section, item: item)
    }

    func showSettingsSection(_ section: SettingsSection) {
        guard let settings else { return }
        showSettings(in: settings.windowID, section: section)
    }

    func closeSettings() { settings = nil }

    /// Settings over the window in front: a workspace window, or the
    /// Workspace Manager, opened when no Runnir window is in front.
    /// Check for Updates… in the app menu: About in the front window, and a check.
    func checkForUpdates() {
        showSettingsInFrontWindow(section: .about)
        Task { await updates?.check(userInitiated: true) }
    }

    func showSettingsInFrontWindow(section: SettingsSection? = nil) {
        if let key = NSApp.keyWindow ?? NSApp.mainWindow,
           let id = windows.first(where: { $0.value.window === key })?.key {
            showSettings(in: id, section: section)
            return
        }
        showManager()
        showSettings(in: Self.managerWindowID, section: section)
    }

    // MARK: Analytics question

    /// The workspace window showing the analytics question (O10); at most one.
    private(set) var analyticsPromptWindowID: UUID?

    /// Shows the question in this window while it is unanswered, the ledger
    /// is on disk and no other window shows it.
    func offerAnalyticsPrompt(windowID: UUID) {
        guard analyticsPromptWindowID == nil, let analytics = core?.analytics,
              analytics.persistent, !analytics.promptAnswered else { return }
        analyticsPromptWindowID = windowID
    }

    /// Counts the first workspace the app opened, once, when Usage analytics
    /// is on: the start of the activation funnel.
    func countFirstWorkspaceIfNeeded() {
        let mark = FirstWorkspaceMark()
        guard let core, mark.shouldCount(level: core.analytics?.level) else { return }
        core.recordUsage(.asyncWorkspacesFirstOpened)
        mark.counted()
    }

    /// The window closed: another one may ask later.
    func releaseAnalyticsPrompt(windowID: UUID) {
        if analyticsPromptWindowID == windowID { analyticsPromptWindowID = nil }
    }

    func answerAnalyticsPrompt(_ level: CoreAnalyticsLevel) async {
        guard await core?.setAnalyticsLevel(level, fromPrompt: true) == true else { return }
        analyticsPromptWindowID = nil
    }

    /// Counts a link opened on GitHub: the new-issue page as Report a Bug,
    /// any other page on github.com or an Enterprise server as Open on
    /// GitHub, except account and app settings.
    func noteOpened(_ url: URL) {
        guard url.scheme == "https" || url.scheme == "http", let host = url.host()?.lowercased() else { return }
        let enterprise = Set((enterpriseServers?.servers ?? []).map(\.ref.webHost))
        guard host == "github.com" || enterprise.contains(host) else { return }
        let path = url.path()
        if host == "github.com", path == BugReportDraft.newIssue.path() {
            core?.recordUsage(.actionAppReportBug)
        } else if !path.hasPrefix("/settings") && !path.hasPrefix("/apps/") && !path.hasPrefix("/login") {
            core?.recordUsage(.actionGithubOpenOnGithub)
        }
    }

    /// The Enterprise servers, for their names in lists and notices; set by
    /// the app delegate.
    @ObservationIgnored var enterpriseServers: EnterpriseServers?

    /// Enterprise server names by server id.
    var enterpriseServerNames: [String: String] {
        Dictionary((enterpriseServers?.servers ?? []).map { ($0.ref.id, $0.name) }, uniquingKeysWith: { first, _ in first })
    }

    /// An Enterprise server's name; nil for github.com or an unknown id.
    func serverName(for serverID: String?) -> String? {
        guard let serverID, !serverID.isEmpty else { return nil }
        return enterpriseServerNames[serverID]
    }
    @ObservationIgnored private var splash: NSWindow?
    @ObservationIgnored private var windows: [UUID: any WorkspaceWindowManaging] = [:]
    /// Workspace windows in the order they went into the Dock, the latest last.
    @ObservationIgnored private var minimizedOrder: [UUID] = []
    @ObservationIgnored private let makeGrant: (WorkspaceRecord) throws -> any RepositoryGranting
    @ObservationIgnored private let makeWorkspaceWindow: (WorkspaceWindowRecord, WorkspaceRecord, (any RepositoryGranting)?, DesktopCoordinator) -> any WorkspaceWindowManaging
    /// The folder bookmark Import and Locate save; tests replace it.
    @ObservationIgnored private let makeBookmark: (URL) throws -> Data
    /// Whether the app on disk is no longer the code that runs (B51); tests
    /// replace it.
    @ObservationIgnored private let codeReplacedOnDisk: () -> Bool
    @ObservationIgnored private var geometryTask: Task<Void, Never>?
    @ObservationIgnored private var bootTask: Task<Void, Never>?
    @ObservationIgnored var terminationInProgress = false
    /// Asks before quitting, closing or switching a window stops a local
    /// run, in Runnir's own dialog in that window; tests replace it.
    @ObservationIgnored var confirmStoppingLocalRuns: @MainActor (DesktopCoordinator, LocalRunStopPrompt, UUID?) async -> Bool = { desktop, prompt, windowID in
        LocalRunStopPrompt.stops(await desktop.ask(prompt.question, in: windowID))
    }
    /// Asks before unsaved workflow edits would be lost, in Runnir's own
    /// dialog in that window; tests replace it.
    @ObservationIgnored var confirmUnsavedChanges: @MainActor (DesktopCoordinator, [String], UUID?) async -> UnsavedChoice = { desktop, files, windowID in
        UnsavedChangesPrompt.choice(await desktop.ask(UnsavedChangesPrompt.question(for: files), in: windowID))
    }
    /// The questions each window shows in its own dialog; nil is the
    /// Workspace Manager.
    @ObservationIgnored private var askers: [UUID?: DialogAsker] = [:]
    /// Windows whose closing, or switching to another workspace, was already
    /// asked about and answered yes.
    @ObservationIgnored private var closeConfirmed: Set<UUID> = []
    @ObservationIgnored private var switchConfirmed: Set<UUID> = []
    /// Brings the Workspace Manager forward, so a notice about a workspace
    /// that did not open is seen from the switcher or the menu bar too;
    /// tests replace it.
    @ObservationIgnored var revealNotice: @MainActor (DesktopCoordinator) -> Void = { $0.showManager() }
    /// Quits Runnir as ⌘Q does; tests replace it.
    @ObservationIgnored var quitApp: @MainActor () -> Void = { NSApp.terminate(nil) }
    /// Opens Runnir again once this process has ended; tests replace it.
    @ObservationIgnored var relaunchAfterExit: @MainActor () -> Void = { _ = try? AppRelaunch.afterExit(bundleURL: Bundle.main.bundleURL) }
    /// Quit and Reopen was chosen and quitting was not cancelled.
    @ObservationIgnored private(set) var reopensAfterQuit = false
    let accountState = AppState()
    /// The app's connection to the single Core process; nil in tests that do not need it.
    let core: CoreHub?
    /// The app-wide GitHub account; nil in tests that do not need it.
    let github: GitHubSession?
    /// Updates by a click (B50); set at launch, nil in tests and in builds
    /// that never update.
    var updates: UpdateCenter?
    /// Starting Runnir at login; set when the app launches.
    var launchAtLogin: LaunchAtLogin?
    /// Saved Run Workflow presets, kept on this Mac.
    let presets: DispatchPresetLibrary
    /// The card that points a workspace's first Overview at Run Locally.
    let localRunIntro = LocalRunIntro()
    /// Favorite workflows of each workspace, kept on this Mac.
    let favorites: WorkflowFavorites
    /// Workflows whose concurrency suggestion the user turned off, per workspace.
    let hintDismissals: ConcurrencyHintDismissals
    /// Repositories starred in the Workspace Manager's GitHub tab.
    let repositoryFavorites: RepositoryFavorites
    /// The GitHub tab's list, kept while the Manager is closed.
    let githubRepositories = GitHubRepositoriesModel()
    /// The user's pull requests, for the menu bar and the Pull Requests window.
    let pullRequests: PullRequestsModel
    /// The user's failed and running runs across repositories (B39), for
    /// the Runs tab and the menu bar icon.
    let watchedRuns: WatchedRunsModel
    /// The Pull Requests window's global shortcut.
    let shortcuts = GlobalShortcutCenter()
    /// Secrets and variables for local runs, per workspace.
    let localRunValues: any LocalRunValueStoring
    /// The notifications Runnir sent, for the bell of every window.
    let inbox: NotificationInbox

    init(store: (any DesktopStateStoring)? = nil,
         core: CoreHub? = nil,
         github: GitHubSession? = nil,
         presets: DispatchPresetLibrary = DispatchPresetLibrary(store: nil),
         favorites: WorkflowFavorites = WorkflowFavorites(store: nil),
         hintDismissals: ConcurrencyHintDismissals = ConcurrencyHintDismissals(),
         repositoryFavorites: RepositoryFavorites = RepositoryFavorites(store: nil),
         pullRequests: PullRequestsModel = PullRequestsModel(store: nil),
         watchedRuns: WatchedRunsModel = WatchedRunsModel(store: nil),
         localRunValues: any LocalRunValueStoring = InMemoryLocalRunValueStore(),
         inbox: NotificationInbox = NotificationInbox(store: nil),
         makeGrant: @escaping (WorkspaceRecord) throws -> any RepositoryGranting = { try RepositoryGrant(record: $0) },
         makeWorkspaceWindow: @escaping (WorkspaceWindowRecord, WorkspaceRecord, (any RepositoryGranting)?, DesktopCoordinator) -> any WorkspaceWindowManaging = {
             WorkspaceWindowController(record: $0, workspace: $1, grant: $2, desktop: $3)
         },
         makeBookmark: @escaping (URL) throws -> Data = {
             try $0.bookmarkData(options: [.withSecurityScope, .securityScopeAllowOnlyReadAccess],
                                 includingResourceValuesForKeys: nil, relativeTo: nil)
         },
         codeReplacedOnDisk: @escaping () -> Bool = RunningCode.replacedOnDisk) {
        self.store = store
        self.core = core
        self.github = github
        self.presets = presets
        self.favorites = favorites
        self.hintDismissals = hintDismissals
        self.repositoryFavorites = repositoryFavorites
        self.pullRequests = pullRequests
        self.watchedRuns = watchedRuns
        self.localRunValues = localRunValues
        self.inbox = inbox
        self.makeGrant = makeGrant
        self.makeWorkspaceWindow = makeWorkspaceWindow
        self.makeBookmark = makeBookmark
        self.codeReplacedOnDisk = codeReplacedOnDisk
    }

    func loadSession() async {
        do {
            let storage: any DesktopStateStoring
            if let store { storage = store } else { storage = try FileDesktopStateStore.live() }
            store = storage
            let loaded = try await Task.detached { try storage.loadForLaunch() }.value
            guard !Task.isCancelled, !terminationInProgress else { return }
            snapshot = loaded.snapshot
            if loaded.restoredFromBackup { message = Self.restoredFromBackupMessage }
        } catch {
            guard !terminationInProgress else { return }
            persistenceBlocked = true
            message = "Local session could not be read. Your repository files have not been changed."
        }
        isLoading = false
    }

    func start() {
        guard bootTask == nil else { return }
        // MCP clients reach this app's Core; their calls are answered here.
        let handler = McpRequestHandler(desktop: self)
        mcpHandler = handler
        core?.mcpRequestHandler = { [weak handler] request in
            await handler?.answer(request) ?? .refusal("Runnir is closing.")
        }
        core?.mcpWithdrawHandler = { [weak handler] id in handler?.withdraw(id) }
        splash = makeWindow(size: NSSize(width: 480, height: 280), title: "Runnir", borderless: true)
        splash?.contentViewController = NSHostingController(rootView: StartupSplashView())
        splash?.makeKeyAndOrderFront(nil)
        bootTask = Task {
            await loadSession()
            guard !Task.isCancelled, !terminationInProgress else { return }
            for record in snapshot.windows { restore(record) }
            #if DEBUG
            importFoldersFromTestEnvironment()
            #endif
            if windows.isEmpty { showManager() }
            splash?.close()
            splash = nil
        }
    }

    #if DEBUG
    /// Debug-only hook for UI tests and the resource measurement script: with
    /// `--ui-testing`, folders listed in RUNNIR_UI_TEST_IMPORT_PATHS (colon
    /// separated) are registered and opened as if chosen in the open panel, so
    /// their bookmarks belong to this app.
    private func importFoldersFromTestEnvironment() {
        let environment = ProcessInfo.processInfo.environment
        guard ProcessInfo.processInfo.arguments.contains("--ui-testing"),
              let list = environment["RUNNIR_UI_TEST_IMPORT_PATHS"] else { return }
        for path in list.split(separator: ":") where !path.isEmpty {
            register(selected: URL(fileURLWithPath: String(path), isDirectory: true))
        }
    }
    #endif

    /// The Workspace Manager's window, once it was shown; for tests.
    var managerWindow: NSWindow? { manager }
    /// The startup splash while Runnir loads its session; for tests.
    var splashWindow: NSWindow? { splash }

    /// The Dock icon was clicked (L04, L09). With a window on screen nothing
    /// changes; otherwise the workspace window that went into the Dock last
    /// comes back, as macOS brings back a minimized window, and with none
    /// the one Workspace Manager opens or comes forward. Runnir decides this
    /// itself, so AppKit adds nothing to it.
    func handleReopen(hasVisibleWindows: Bool) {
        guard !hasVisibleWindows, !isLoading else { return }
        minimizedOrder.removeAll { windows[$0]?.isMinimized != true }
        let minimized = minimizedOrder.last.flatMap { windows[$0] }
            ?? windows.values.first { $0.isMinimized }
        if let minimized {
            minimized.restoreFromDock()
            NSApp.activate()
        } else {
            showManager()
        }
    }

    /// Whether a window the user works in is on screen: a status item's
    /// window, a panel or a minimized window does not count.
    static func hasWindowOnScreen(_ windows: [NSWindow]) -> Bool {
        windows.contains { $0.isVisible && !$0.isMiniaturized && $0.canBecomeMain }
    }

    /// A workspace window went into the Dock.
    func didMinimize(_ id: UUID) {
        minimizedOrder.removeAll { $0 == id }
        minimizedOrder.append(id)
    }

    func showManager() {
        if manager == nil {
            // Wide enough for the GitHub tab's list next to a repository.
            let window = makeWindow(size: NSSize(width: 1000, height: 660), title: "Workspaces")
            window.minSize = NSSize(width: 820, height: 520)
            window.contentViewController = NSHostingController(rootView: WorkspaceManagerView(desktop: self)
                .usageAnalytics(desktop: self).handPointerButtons())
            window.setContentSize(NSSize(width: 1000, height: 660))
            window.identifier = NSUserInterfaceItemIdentifier("workspace-manager")
            // Only the close button: the Manager is not minimized or zoomed.
            window.standardWindowButton(.miniaturizeButton)?.isHidden = true
            window.standardWindowButton(.zoomButton)?.isHidden = true
            window.collectionBehavior.insert(.fullScreenNone)
            manager = window
        }
        manager?.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
    }

    /// The Pull Requests window: open pull requests with their CI and those
    /// closed in the last day, or the user's runs across repositories.
    func showPullRequests() {
        if pullRequestsWindow == nil {
            let window = makeWindow(size: NSSize(width: 560, height: 640), title: "Pull Requests")
            window.minSize = NSSize(width: 480, height: 360)
            let hosting = NSHostingController(rootView: PullRequestsWindowView(model: pullRequests, desktop: self)
                .environment(\.openRunnirSettings) { [weak self] section in self?.showSettingsInFrontWindow(section: section) }
                .usageAnalytics(desktop: self)
                .handPointerButtons())
            // The window's title follows the tab: "Pull Requests" or "Runs".
            hosting.sceneBridgingOptions = [.title]
            window.contentViewController = hosting
            window.setContentSize(NSSize(width: 560, height: 640))
            window.identifier = NSUserInterfaceItemIdentifier("pull-requests")
            // The shortcut works from any app: the window comes to the Space
            // the user is on instead of switching to its own.
            window.collectionBehavior.insert(.moveToActiveSpace)
            pullRequestsWindow = window
        }
        guard let window = pullRequestsWindow else { return }
        // Runnir may be hidden or the window minimized when the shortcut is
        // pressed in another app.
        if NSApp.isHidden { NSApp.unhide(nil) }
        if window.isMiniaturized { window.deminiaturize(nil) }
        NSApp.activate(ignoringOtherApps: true)
        window.makeKeyAndOrderFront(nil)
        // In front even when macOS keeps another app active.
        window.orderFrontRegardless()
    }

    /// "Open Quickly": the switcher in the key workspace window, or the
    /// Workspace Manager when no workspace window is in front.
    func showSwitcher() {
        if let controller = windows.values.first(where: { $0.window?.isKeyWindow == true }) {
            controller.showSwitcher()
        } else {
            showManager()
        }
    }

    /// The window of a workspace window record, for sheets shown on it.
    func window(_ windowID: UUID) -> NSWindow? { windows[windowID]?.window }

    func openCount(_ workspaceID: UUID) -> Int {
        windows.values.filter { $0.record.workspaceID == workspaceID }.count
    }

    func focus(_ workspaceID: UUID) {
        windows.values.first { $0.record.workspaceID == workspaceID }?.window?.makeKeyAndOrderFront(nil)
        manager?.orderOut(nil)
    }

    func importRepository(relinkID: UUID? = nil, reuseWindowID: UUID? = nil) {
        guard !isLoading, !persistenceBlocked else { return }
        let panel = NSOpenPanel()
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.allowsMultipleSelection = false
        panel.prompt = relinkID == nil ? "Import Repository" : "Locate Repository"
        panel.message = "Choose a local Git working tree. Runnir changes a workflow file in it only when you save that file."
        // Locating starts in the folder Runnir knew: Locate Repository then
        // chooses it as it is.
        if let relinkID, let workspace = snapshot.workspaces.first(where: { $0.id == relinkID }) {
            panel.directoryURL = URL(fileURLWithPath: workspace.path, isDirectory: true)
        }
        guard panel.runModal() == .OK, let selected = panel.url else { return }
        guard relinkID == nil, let core else {
            register(selected: selected, relinkID: relinkID, reuseWindowID: reuseWindowID)
            return
        }
        // A folder the CLI used first has a workspace id in the Core's
        // index: the new workspace takes it and finds its database.
        Task {
            let root = (try? RepositoryReader.canonicalRepository(selected))?.path ?? selected.path
            let indexed = await core.folderWorkspaceID(path: root)
            register(selected: selected, reuseWindowID: reuseWindowID, indexedID: indexed)
        }
    }

    /// Registers a chosen folder and opens it in a window. The open panel, the
    /// debug import hook and tests end here. A failure brings the Workspace
    /// Manager forward with its message.
    /// `indexedID` is the id the Core's folder index has for the folder; a
    /// workspace registered for the first time takes it.
    func register(selected: URL, relinkID: UUID? = nil, reuseWindowID: UUID? = nil, indexedID: UUID? = nil) {
        // A new window would not fit: say so before saving a registration.
        if relinkID == nil, reuseWindowID == nil, snapshot.windows.count >= DesktopSnapshot.maxWindows {
            message = Self.tooManyWindowsMessage
            revealNotice(self)
            return
        }
        let accessing = selected.startAccessingSecurityScopedResource()
        defer { if accessing { selected.stopAccessingSecurityScopedResource() } }
        do {
            let root = try RepositoryReader.canonicalRepository(selected)
            let bookmark: Data
            do { bookmark = try makeBookmark(selected) } catch { throw FolderBookmarkRefused(reason: error.localizedDescription) }
            var candidate = snapshot
            if let conflicting = candidate.workspaces.first(where: { $0.path == root.path }),
               let relinkID, conflicting.id != relinkID {
                message = "This folder is already registered as another workspace. Open that workspace instead."
                revealNotice(self)
                return
            }
            let identity = relinkID ?? candidate.workspaces.first(where: { $0.path == root.path })?.id ?? indexedID ?? UUID()
            let record = WorkspaceRecord(id: identity, path: root.path, name: root.lastPathComponent,
                                         bookmark: bookmark, lastOpenedAt: Date())
            if relinkID != nil {
                try relinkWorkspace(record)
                if openCount(identity) > 0 { focus(identity) }
                else { try open(record, reuseWindowID: reuseWindowID) }
            } else {
                candidate.workspaces.removeAll { $0.id == identity }
                candidate.workspaces.append(record)
                try commit(candidate)
                try open(record, reuseWindowID: reuseWindowID)
            }
        } catch RepositoryAccessError.notRepository {
            message = Self.notRepositoryMessage
            revealNotice(self)
        } catch DesktopStoreError.tooManyWindows {
            message = Self.tooManyWindowsMessage
            revealNotice(self)
        } catch {
            if codeReplacedOnDisk() {
                showReplacedOnDisk()
                return
            }
            if let refused = error as? FolderBookmarkRefused {
                message = Self.bookmarkRefusedMessage(refused.reason)
            } else {
                message = Self.folderAccessMessage
            }
            revealNotice(self)
        }
    }

    func relinkWorkspace(_ workspace: WorkspaceRecord) throws {
        guard !isLoading, snapshot.workspaces.contains(where: { $0.id == workspace.id }) else {
            throw DesktopStoreError.invalidState
        }
        var prepared: [(any WorkspaceWindowManaging, any RepositoryGranting)] = []
        do {
            for controller in windows.values where controller.record.workspaceID == workspace.id {
                prepared.append((controller, try makeGrant(workspace)))
            }
            var candidate = snapshot
            candidate.workspaces.removeAll { $0.id == workspace.id }
            candidate.workspaces.append(workspace)
            try commit(candidate)
        } catch {
            for (_, grant) in prepared { grant.stop() }
            throw error
        }
        for (controller, grant) in prepared {
            controller.attach(record: controller.record, workspace: workspace, grant: grant)
            core?.attach(windowID: controller.record.id, workspaceID: workspace.id, path: workspace.path)
        }
    }

    static let restoredFromBackupMessage = "The saved session could not be read. Workspaces were restored from a backup; windows were not reopened."
    static let tooManyWindowsMessage = "Runnir keeps at most \(DesktopSnapshot.maxWindows) windows open. Close a window to open another."
    static let notRepositoryMessage = "This folder is not a Git working tree. Choose a folder containing a .git marker."
    static let folderAccessMessage = "The repository could not be opened. Check folder access or choose Locate to grant access again."
    static let replacedOnDiskMessage = "Runnir was replaced on disk while it was running, and macOS no longer lets this copy open folders. Quit Runnir and open it again."
    static let replacedOnDiskRefusal = "Runnir was replaced on disk while it was running and cannot open folders until it is opened again. Quit and open Runnir, then try again."
    static func bookmarkRefusedMessage(_ reason: String) -> String { "macOS did not let Runnir keep access to this folder: \(reason)" }

    /// Runnir was replaced on disk while it runs (B51): the Manager says so
    /// and offers Quit and Reopen instead of Locate.
    private func showReplacedOnDisk() {
        notice = Notice(text: Self.replacedOnDiskMessage, reopens: true)
        revealNotice(self)
    }

    func openRegistered(_ workspace: WorkspaceRecord, reuseWindowID: UUID? = nil) {
        do { try open(workspace, reuseWindowID: reuseWindowID) }
        catch DesktopStoreError.tooManyWindows {
            message = Self.tooManyWindowsMessage
            revealNotice(self)
        } catch {
            if codeReplacedOnDisk() {
                showReplacedOnDisk()
                return
            }
            notice = Notice(text: "Runnir can't open \(workspace.name): it has no access to \(WorkspaceSwitcher.abbreviate(workspace.path)) anymore. Locate the folder to give access again; open windows stay as they are.",
                            locate: workspace.id)
            revealNotice(self)
        }
    }

    private func open(_ workspace: WorkspaceRecord, reuseWindowID: UUID? = nil) throws {
        guard !isLoading else { throw DesktopStoreError.invalidState }
        if reuseWindowID == nil, snapshot.windows.count >= DesktopSnapshot.maxWindows { throw DesktopStoreError.tooManyWindows }
        let grant = try makeGrant(workspace)
        let workspace = reconcile(workspace, with: grant)
        var candidate = snapshot
        if let index = candidate.workspaces.firstIndex(where: { $0.id == workspace.id }) {
            candidate.workspaces[index].lastOpenedAt = Date()
        }
        if let reuseWindowID, let current = windows[reuseWindowID] {
            // Another workspace in this window first asks what switching
            // would lose, then opens again with the answer.
            if current.record.workspaceID != workspace.id, switchConfirmed.remove(reuseWindowID) == nil,
               asksBeforeLeaving(reuseWindowID) {
                grant.stop()
                Task {
                    if await confirmLeaving(reuseWindowID, action: .switchWorkspace) {
                        switchConfirmed.insert(reuseWindowID)
                        openRegistered(workspace, reuseWindowID: reuseWindowID)
                    }
                }
                return
            }
            candidate.associate(windowID: reuseWindowID, workspaceID: workspace.id)
            guard let record = candidate.windows.first(where: { $0.id == reuseWindowID }) else {
                grant.stop()
                return
            }
            do { try commit(candidate) } catch { grant.stop(); throw error }
            if current.record.workspaceID != workspace.id { cancelMcpPrompts(in: reuseWindowID) }
            current.attach(record: record, workspace: workspace, grant: grant)
            core?.attach(windowID: reuseWindowID, workspaceID: workspace.id, path: workspace.path)
            current.window?.makeKeyAndOrderFront(nil)
        } else {
            let record = WorkspaceWindowRecord(id: UUID(), workspaceID: workspace.id)
            candidate.windows.append(record)
            do { try commit(candidate) } catch { grant.stop(); throw error }
            let reference = frontWorkspaceWindow?.frame
            let controller = makeWorkspaceWindow(record, workspace, grant, self)
            // A new window opens down and to the right of the one in front,
            // not on top of it.
            if let reference, let window = controller.window {
                let screen = NSScreen.screens.first { $0.frame.intersects(reference) }?.visibleFrame ?? reference
                window.setFrame(Self.cascadedFrame(size: window.frame.size, after: reference, in: screen), display: false)
            }
            windows[record.id] = controller
            core?.attach(windowID: record.id, workspaceID: workspace.id, path: workspace.path)
            controller.showWindow(nil)
        }
        manager?.orderOut(nil)
        message = nil
    }

    /// The workspace window nearest the front.
    private var frontWorkspaceWindow: NSWindow? {
        NSApp?.orderedWindows.first { window in windows.values.contains { $0.window === window } && window.isVisible }
    }

    /// Where a new window goes: its top left 26 points right of and below
    /// `reference`'s, back to the top left of `screen` when it would not fit.
    static func cascadedFrame(size: NSSize, after reference: NSRect, in screen: NSRect, step: CGFloat = 26) -> NSRect {
        var frame = NSRect(x: reference.minX + step, y: reference.maxY - step - size.height, width: size.width, height: size.height)
        if frame.maxX > screen.maxX || frame.minY < screen.minY {
            frame.origin = NSPoint(x: screen.minX + step, y: screen.maxY - step - size.height)
        }
        return frame
    }

    private func restore(_ record: WorkspaceWindowRecord) {
        guard var workspace = snapshot.workspaces.first(where: { $0.id == record.workspaceID }) else { return }
        let grant = try? makeGrant(workspace)
        if let grant { workspace = reconcile(workspace, with: grant) }
        let controller = makeWorkspaceWindow(record, workspace, grant, self)
        windows[record.id] = controller
        // Without a grant the folder is missing; the window offers to locate it.
        if grant != nil { core?.attach(windowID: record.id, workspaceID: workspace.id, path: workspace.path) }
        controller.showWindow(nil)
    }

    /// Keeps a workspace record in step with what its grant resolved: a fresh
    /// bookmark for a stale one, and the folder's current path after a move,
    /// so the next launch and the Core use the right folder. A name that was
    /// the old folder name follows a rename. When saving fails the resolved
    /// values are still used for this session.
    private func reconcile(_ workspace: WorkspaceRecord, with grant: any RepositoryGranting) -> WorkspaceRecord {
        var updated = workspace
        if let bookmark = grant.refreshedBookmark { updated.bookmark = bookmark }
        if grant.url.path != workspace.path {
            updated.path = grant.url.path
            if workspace.name == URL(fileURLWithPath: workspace.path).lastPathComponent {
                updated.name = grant.url.lastPathComponent
            }
        }
        guard updated != workspace,
              let index = snapshot.workspaces.firstIndex(where: { $0.id == workspace.id }) else { return updated }
        var candidate = snapshot
        candidate.workspaces[index].bookmark = updated.bookmark
        candidate.workspaces[index].path = updated.path
        candidate.workspaces[index].name = updated.name
        try? commit(candidate)
        return updated
    }

    func removeRegistration(_ workspace: WorkspaceRecord) {
        guard openCount(workspace.id) == 0 else { return }
        var candidate = snapshot
        candidate.workspaces.removeAll { $0.id == workspace.id }
        do {
            try commit(candidate)
            presets.removeAll(workspaceID: workspace.id)
            favorites.removeAll(workspaceID: workspace.id)
            hintDismissals.removeAll(workspaceID: workspace.id)
            Task { [localRunValues] in try? await localRunValues.removeAll(workspaceID: workspace.id) }
            // Its saved activity and local run history go too. A Core that is
            // not running leaves them; Settings › Storage then lists them as
            // a removed workspace to delete.
            if let core {
                Task { [weak self] in
                    if await !core.deleteWorkspaceData(workspace.id) {
                        self?.message = "\(workspace.name) was removed, but its saved data could not be deleted now. Settings › Storage lists it as a removed workspace."
                    }
                }
            }
        }
        catch { message = "Registration could not be removed. Repository files were not changed." }
    }

    /// The registered workspace whose origin is this repository, by its
    /// `GitHubRepositoryRef.key` ("owner/name" on github.com, "<server
    /// id>:owner/name" on an Enterprise server; not case-sensitive); the most
    /// recently opened when several are. A malformed key matches nothing; it
    /// never makes the registry unreadable.
    func workspace(forGitHubRepository key: String) -> WorkspaceRecord? {
        guard GitHubRepositoryRef(key: key) != nil else { return nil }
        return snapshot.workspaces
            .filter { $0.githubRepository?.caseInsensitiveCompare(key) == .orderedSame }
            .max { $0.lastOpenedAt < $1.lastOpenedAt }
    }

    func workspace(for ref: GitHubRepositoryRef) -> WorkspaceRecord? {
        workspace(forGitHubRepository: ref.key)
    }

    /// Remembers which GitHub repository a workspace's origin points at, by
    /// its key, so the GitHub tab can open its local clone.
    func noteGitHubRepository(_ key: String?, workspaceID: UUID) {
        guard let index = snapshot.workspaces.firstIndex(where: { $0.id == workspaceID }),
              snapshot.workspaces[index].githubRepository != key,
              key.map({ GitHubRepositoryRef(key: $0) != nil }) ?? true else { return }
        var candidate = snapshot
        candidate.workspaces[index].githubRepository = key
        try? commit(candidate)
    }

    /// Registered working trees whose origin Runnir asked about this launch.
    @ObservationIgnored private var originsAsked: Set<UUID> = []

    /// Finds the GitHub repository of registered working trees that Runnir
    /// has not opened since it began to remember it, so the GitHub tab can
    /// open their clones at once. Each is asked once per launch, through
    /// the Core, without opening it.
    func findGitHubOrigins() async {
        guard let core, !isLoading, !persistenceBlocked else { return }
        let pending = snapshot.workspaces.filter { $0.githubRepository == nil && !originsAsked.contains($0.id) }
        guard !pending.isEmpty, let found = await core.githubOrigins(paths: pending.map(\.path)) else { return }
        originsAsked.formUnion(pending.map(\.id))
        var candidate = snapshot
        var changed = false
        for index in candidate.workspaces.indices where candidate.workspaces[index].githubRepository == nil {
            guard let ref = found[candidate.workspaces[index].path], GitHubRepositoryRef(key: ref.key) != nil else { continue }
            candidate.workspaces[index].githubRepository = ref.key
            changed = true
        }
        if changed { try? commit(candidate) }
    }

    /// An entry of the bell's list was chosen: it is read, and what the
    /// notification was about opens, as when its notification is clicked.
    func openInboxEntry(_ entry: InboxEntry) {
        inbox.markRead(entry.id)
        if let url = entry.url {
            NSWorkspace.shared.open(url)
        } else if let workspaceID = entry.workspaceID {
            showLocalRunNotification(entry.id, workspaceID: workspaceID)
        }
    }

    /// A local run notification, opened from the bell or from macOS: Runnir
    /// comes forward with the run in its workspace's Local run tab.
    func showLocalRunNotification(_ id: String, workspaceID: UUID) {
        guard let workspace = snapshot.workspaces.first(where: { $0.id == workspaceID }) else { return }
        NSApp.activate()
        if let executionID = RunNotification.localRunID(of: id) {
            showRun(.localRun(executionID: executionID), workspaceID: workspaceID)
        } else {
            openOrFocus(workspace)
        }
    }

    /// A search result was chosen in a window. Settings open over that window,
    /// a pull request opens on GitHub, anything else is shown in a window of
    /// the result's workspace: this one when it is the same, else the one
    /// opened or brought forward for it.
    func open(_ destination: SearchDestination, workspaceID: UUID?, from windowID: UUID) {
        switch destination {
        case .setting(let section, let item):
            showSettings(in: windowID, section: section, item: item)
        case .pullRequest(let url):
            if let url { NSWorkspace.shared.open(url) }
        case .run, .runsList, .workflow, .localRuns, .localRun, .fileLine:
            guard let workspaceID, snapshot.workspaces.contains(where: { $0.id == workspaceID }) else { return }
            if let own = windows[windowID], own.record.workspaceID == workspaceID {
                own.navigate(to: destination)
                return
            }
            showRun(destination, workspaceID: workspaceID)
        }
    }

    /// Shows a run in a window of its workspace, opened or brought forward,
    /// as a global search result does (B43).
    func showRun(_ destination: SearchDestination, workspaceID: UUID) {
        guard let workspace = snapshot.workspaces.first(where: { $0.id == workspaceID }) else { return }
        openOrFocus(workspace)
        windows.values.first { $0.record.workspaceID == workspaceID }?.navigate(to: destination)
    }

    /// What the Runs tab watches: workspaces' repositories, then starred ones (B39).
    var watchedRepositories: [CoreWatchedRepository] {
        WatchedRepositories.of(workspaces: snapshot.workspaces, isOpen: { openCount($0) > 0 }, starred: repositoryFavorites.names)
    }

    /// Signed in to github.com or to any Enterprise server.
    var isSignedIn: Bool { github?.user != nil || !(core?.signedInServers.isEmpty ?? true) }

    /// Reads both menu bar lists again where they are older than a minute,
    /// as the menu or the window opens: the menu bar icon shows both.
    func refreshMenuListsIfStale() async {
        guard let core else { return }
        async let pullRequests: Void = self.pullRequests.refreshIfStale(hub: core)
        async let runs: Void = watchedRuns.refreshIfStale(hub: core)
        _ = await (pullRequests, runs)
    }

    func openOrFocus(_ workspace: WorkspaceRecord) {
        if openCount(workspace.id) > 0 { focus(workspace.id) } else { openRegistered(workspace) }
    }

    /// A workflow file of a workspace was renamed: its star moves with it,
    /// and its presets are copied to the new name (see
    /// `DispatchPresetLibrary.copyWorkflowPresets`).
    func workflowRenamed(workspaceID: UUID, from oldPath: String, to newPath: String) {
        presets.copyWorkflowPresets(workspaceID: workspaceID, from: oldPath, to: newPath)
        favorites.moveWorkflow(workspaceID: workspaceID, from: oldPath, to: newPath)
    }

    func selectSection(_ section: AppSection, windowID: UUID) {
        guard let index = snapshot.windows.firstIndex(where: { $0.id == windowID }) else { return }
        var candidate = snapshot
        candidate.windows[index].section = section
        do { try commit(candidate); windows[windowID]?.record.section = section }
        catch { message = "Window navigation could not be saved." }
    }

    func selectRunsMode(_ mode: RunsMode, windowID: UUID) {
        guard let index = snapshot.windows.firstIndex(where: { $0.id == windowID }) else { return }
        var candidate = snapshot
        candidate.windows[index].runsMode = mode
        do { try commit(candidate); windows[windowID]?.record.runsMode = mode }
        catch { message = "Window navigation could not be saved." }
    }

    /// Whether the window closes now. One with unsaved edits or the local
    /// run of its workspace stays open while Runnir asks in its dialog, and
    /// closes once the answer lets it.
    func shouldClose(_ id: UUID) -> Bool {
        if terminationInProgress { return true }
        // A window stays while its question is open, as with a sheet.
        if askers[id]?.question != nil { return false }
        if closeConfirmed.remove(id) == nil, asksBeforeLeaving(id) {
            Task {
                if await confirmLeaving(id, action: .closeWindow) {
                    closeConfirmed.insert(id)
                    windows[id]?.window?.performClose(nil)
                }
            }
            return false
        }
        var candidate = snapshot
        candidate.closeWindow(id)
        do { try commit(candidate); return true }
        catch {
            tell("The window could not be removed from the saved session. It will stay open so you can retry.", in: id)
            return false
        }
    }

    /// Whether closing the window, or opening another workspace in it, asks
    /// first: it has unsaved edits, or it is its workspace's last window
    /// and the workspace has a local run going.
    private func asksBeforeLeaving(_ id: UUID) -> Bool {
        !(windows[id]?.unsavedNames.isEmpty ?? true) || core?.localRunEnding(withWindow: id) != nil
    }

    /// Asks, in the window's dialog, what closing it or opening another
    /// workspace in it would lose: its unsaved edits, saved first when the
    /// answer is Save (a failed save keeps the window with the reason in the
    /// editor), and the local run that leaving the workspace's last window
    /// stops. True when the window may go on.
    func confirmLeaving(_ id: UUID, action: LocalRunStopPrompt.Action) async -> Bool {
        if let controller = windows[id], case let names = controller.unsavedNames, !names.isEmpty {
            switch await confirmUnsavedChanges(self, names, id) {
            case .cancel: return false
            case .save: guard await controller.saveUnsavedChanges() else { return false }
            case .discard: break
            }
        }
        if let core, let run = core.localRunEnding(withWindow: id),
           !(await confirmStoppingLocalRuns(self, LocalRunStopPrompt(action: action, runs: [core.describe(run)]), id)) {
            return false
        }
        return true
    }

    func didClose(_ id: UUID) {
        guard !terminationInProgress else { return }
        minimizedOrder.removeAll { $0 == id }
        // Whatever still waits on the window gets its cancel answer: a quit
        // waiting for it ends, and an MCP client hears nothing happened.
        askers.removeValue(forKey: id)?.cancel()
        cancelMcpPrompts(in: id)
        let grant = windows.removeValue(forKey: id)?.grant
        // The folder access ends only once the Core has closed the repository,
        // so a scan still running in the Core never loses it midway.
        if let core {
            core.detach(windowID: id) { grant?.stop() }
        } else {
            grant?.stop()
        }
    }

    func geometryChanged() {
        guard !terminationInProgress else { return }
        geometryTask?.cancel()
        geometryTask = Task {
            try? await Task.sleep(for: .milliseconds(350))
            guard !Task.isCancelled else { return }
            do { try saveGeometry() } catch { message = "Window positions could not be saved." }
        }
    }

    private func saveGeometry() throws {
        var candidate = snapshot
        for index in candidate.windows.indices {
            if let frame = windows[candidate.windows[index].id]?.window?.frame {
                candidate.windows[index].frame = WindowGeometry(x: frame.minX, y: frame.minY, width: frame.width, height: frame.height)
            }
        }
        try commit(candidate)
    }

    enum QuitDecision: Equatable {
        case proceed, cancel, saveFirst
    }

    /// Whether quitting asks first: some window has unsaved workflow edits,
    /// or a local run is going.
    var quitAsks: Bool {
        windows.values.contains { !$0.unsavedNames.isEmpty } || !(core?.activeLocalRuns.isEmpty ?? true)
    }

    /// Asks what quitting would lose, saves the edits when asked, and
    /// prepares to quit; true when Runnir may quit.
    func confirmQuitting() async -> Bool {
        switch await unsavedEditsQuitDecision() {
        case .cancel: return false
        case .saveFirst: guard await saveAllUnsavedWorkflows() else { return false }
        case .proceed: break
        }
        return await confirmQuitStopsLocalRuns() && prepareToQuit()
    }

    /// Whether quitting can go ahead with the unsaved workflow edits of all
    /// windows: asks once for all of them, in a window that has some.
    func unsavedEditsQuitDecision() async -> QuitDecision {
        let names = windows.values.flatMap(\.unsavedNames).sorted()
        guard !names.isEmpty else { return .proceed }
        let windowID = windows.first { !$0.value.unsavedNames.isEmpty }?.key
        switch await confirmUnsavedChanges(self, names, windowID) {
        case .save: return .saveFirst
        case .discard: return .proceed
        case .cancel: return .cancel
        }
    }

    /// Saves every window's unsaved edits; false when any could not be saved.
    func saveAllUnsavedWorkflows() async -> Bool {
        var saved = true
        for controller in windows.values where !controller.unsavedNames.isEmpty {
            if !(await controller.saveUnsavedChanges()) { saved = false }
        }
        return saved
    }

    /// Quitting stops the Core and with it every local run; asks first, in
    /// the workspace window in front.
    func confirmQuitStopsLocalRuns() async -> Bool {
        guard let core else { return true }
        let runs = core.activeLocalRuns
        guard !runs.isEmpty else { return true }
        return await confirmStoppingLocalRuns(self, LocalRunStopPrompt(action: .quit, runs: runs.map(core.describe)), frontWorkspaceWindowID)
    }

    func prepareToQuit() -> Bool {
        bootTask?.cancel()
        geometryTask?.cancel()
        guard !isLoading, !persistenceBlocked else { terminationInProgress = true; return true }
        do {
            try saveGeometry()
            terminationInProgress = true
            return true
        } catch {
            tell("The current session could not be saved. Quit was cancelled; retry after checking available storage.", in: frontWorkspaceWindowID)
            return false
        }
    }

    /// Quit and Reopen (B51): quits as ⌘Q does, asking first about unsaved
    /// edits and local runs, and opens Runnir again once quitting goes ahead.
    func quitAndReopen() {
        reopensAfterQuit = true
        quitApp()
    }

    /// Quitting was cancelled: Runnir stays open and a later quit does not
    /// reopen it.
    func quitWasCancelled() {
        reopensAfterQuit = false
    }

    /// Runnir is quitting: after Quit and Reopen, the app at the same path
    /// opens once this process has ended.
    func reopenAfterQuitIfAsked() {
        guard reopensAfterQuit else { return }
        reopensAfterQuit = false
        relaunchAfterExit()
    }

    private func commit(_ candidate: DesktopSnapshot) throws {
        guard !isLoading, !persistenceBlocked, let store else { throw DesktopStoreError.ioFailure }
        try store.save(candidate)
        snapshot = candidate
    }

    func resetUnreadableSession() async {
        guard persistenceBlocked, let fileStore = store as? FileDesktopStateStore else { return }
        let question = DialogAsker.Question(
            title: "Reset local workspace registration and session?",
            message: "The unreadable file will be preserved as a backup. Repository files, Keychain and other workspace data will not be deleted.",
            choices: [DialogChoice(title: "Cancel"), DialogChoice(title: "Back Up and Reset", kind: .destructive)], cancel: 0)
        guard await ask(question, in: nil) == 1, persistenceBlocked else { return }
        do {
            try fileStore.preserveUnreadable()
            try fileStore.save(DesktopSnapshot())
            snapshot = DesktopSnapshot()
            persistenceBlocked = false
            message = nil
        } catch { message = "The backup/reset failed. The original session has been preserved." }
    }

    /// The dialog a window shows the questions of; nil is the Workspace
    /// Manager.
    func asker(for windowID: UUID?) -> DialogAsker {
        if let asker = askers[windowID] { return asker }
        let asker = DialogAsker()
        askers[windowID] = asker
        return asker
    }

    /// The questions of MCP clients a window shows answer Cancel: the
    /// window closes, or shows another workspace.
    private func cancelMcpPrompts(in windowID: UUID) {
        if let prompt = mcpPrompt, prompt.windowID == windowID { prompt.cancel() }
        if let prompt = mcpRunPrompt, prompt.windowID == windowID { prompt.cancel() }
    }

    /// Asks in Runnir's own dialog in the workspace window, brought to the
    /// front with Runnir (quitting from the Dock or at logout leaves it
    /// behind); in the Workspace Manager when there is no such window.
    func ask(_ question: DialogAsker.Question, in windowID: UUID?) async -> Int {
        NSApp?.activate()
        if let windowID, let controller = windows[windowID] {
            controller.window?.makeKeyAndOrderFront(nil)
            return await asker(for: windowID).ask(question)
        }
        showManager()
        return await asker(for: nil).ask(question)
    }

    /// Says that the session could not be saved, without waiting for OK.
    private func tell(_ text: String, in windowID: UUID?) {
        let question = DialogAsker.Question(title: "Could not save session", message: text,
                                            choices: [DialogChoice(title: "OK", kind: .action)], cancel: 0)
        Task { _ = await ask(question, in: windowID) }
    }

    /// The id of the workspace window nearest the front.
    private var frontWorkspaceWindowID: UUID? {
        guard let front = frontWorkspaceWindow else { return windows.keys.first }
        return windows.first { $0.value.window === front }?.key
    }

    private func makeWindow(size: NSSize, title: String, borderless: Bool = false) -> NSWindow {
        let window = NSWindow(contentRect: NSRect(origin: .zero, size: size),
            styleMask: borderless ? [.borderless] : [.titled, .closable, .miniaturizable, .resizable, .fullSizeContentView],
            backing: .buffered, defer: false)
        window.title = title
        window.isReleasedWhenClosed = false
        window.isRestorable = false
        window.titlebarAppearsTransparent = true
        window.titleVisibility = .hidden
        window.backgroundColor = .windowBackgroundColor
        window.center()
        return window
    }
}

@MainActor
final class WorkspaceWindowController: NSWindowController, NSWindowDelegate, WorkspaceWindowManaging {
    var record: WorkspaceWindowRecord
    var grant: (any RepositoryGranting)?
    private let desktop: DesktopCoordinator
    private var state: AppState?
    private var buttonLine: WindowButtonLine?

    init(record: WorkspaceWindowRecord, workspace: WorkspaceRecord, grant: (any RepositoryGranting)?, desktop: DesktopCoordinator) {
        self.record = record
        self.grant = grant
        self.desktop = desktop
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 1280, height: 800),
                              styleMask: [.titled, .closable, .miniaturizable, .resizable, .fullSizeContentView], backing: .buffered, defer: false)
        super.init(window: window)
        window.isReleasedWhenClosed = false
        window.isRestorable = false
        window.minSize = NSSize(width: 980, height: 640)
        window.titlebarAppearsTransparent = true
        window.titleVisibility = .hidden
        window.identifier = NSUserInterfaceItemIdentifier(record.id.uuidString)
        window.delegate = self
        window.center()
        if let saved = record.frame {
            window.setFrame(Self.restoredFrame(saved, screens: NSScreen.screens.map(\.visibleFrame)), display: false)
        }
        installContent(workspace)
        buttonLine = WindowButtonLine(window: window, middle: DesktopWorkspaceView.titleStripHeight / 2)
    }

    required init?(coder: NSCoder) { nil }

    /// Where a saved window opens: on the screen it overlaps most, or the
    /// first screen when its own is gone (a monitor unplugged, a smaller
    /// resolution), at least 980 by 640 and never larger than that screen,
    /// moved inside it.
    static func restoredFrame(_ saved: WindowGeometry, screens: [NSRect]) -> NSRect {
        let frame = NSRect(x: saved.x, y: saved.y, width: saved.width, height: saved.height)
        func overlap(_ screen: NSRect) -> CGFloat {
            let shared = screen.intersection(frame)
            return shared.isNull ? 0 : shared.width * shared.height
        }
        let fallback = screens.first ?? NSRect(x: 0, y: 0, width: 1280, height: 800)
        let screen = screens.max { overlap($0) < overlap($1) }.flatMap { overlap($0) > 0 ? $0 : nil } ?? fallback
        let width = min(max(frame.width, 980), screen.width)
        let height = min(max(frame.height, 640), screen.height)
        return NSRect(x: min(max(frame.minX, screen.minX), screen.maxX - width),
                      y: min(max(frame.minY, screen.minY), screen.maxY - height), width: width, height: height)
    }

    func attach(record: WorkspaceWindowRecord, workspace: WorkspaceRecord, grant: any RepositoryGranting) {
        // The same workspace with renewed folder access (Locate) keeps the
        // editor and Secrets and Variables with any edits in them; another
        // workspace starts fresh.
        let kept = record.workspaceID == self.record.workspaceID ? state : nil
        self.grant?.stop()
        self.grant = grant
        self.record = record
        installContent(workspace, keeping: kept)
    }

    /// The window's editor, for tests.
    var files: WorkspaceFilesModel? { state?.files }
    /// The window's Secrets and Variables, for tests.
    var values: WorkspaceValuesModel? { state?.values }

    private func installContent(_ workspace: WorkspaceRecord, keeping kept: AppState? = nil) {
        let frame = window?.frame
        let state = kept.map { AppState(files: $0.files, values: $0.values) } ?? AppState()
        self.state = state
        state.selectedSection = record.section.restored
        state.runsMode = record.runsMode ?? .list
        window?.title = workspace.name + " - Runnir"
        window?.contentViewController = NSHostingController(rootView:
            DesktopWorkspaceView(desktop: desktop, workspace: workspace, windowID: record.id, reader: grant?.reader)
                .environment(state)
                .usageAnalytics(desktop: desktop)
                .handPointerButtons())
        if let frame { window?.setFrame(frame, display: false) }
    }

    func showSwitcher() {
        window?.makeKeyAndOrderFront(nil)
        state?.showingSwitcher = true
    }

    func navigate(to destination: SearchDestination) {
        window?.makeKeyAndOrderFront(nil)
        state?.go(to: destination)
    }

    var unsavedNames: [String] {
        var names: [String] = []
        if let files = state?.files, files.isDirty, let name = files.selected?.name { names.append(name) }
        if state?.values.isDirty == true { names.append("Secrets and Variables") }
        return names
    }

    func saveUnsavedChanges() async -> Bool {
        guard let state else { return true }
        var saved = true
        if state.files.isDirty {
            guard let core = desktop.core else { return false }
            saved = await state.files.save(hub: core, workspaceID: record.workspaceID)
            if saved { await state.files.validate(hub: core, workspaceID: record.workspaceID) }
        }
        if state.values.isDirty {
            saved = await state.values.save(workspaceID: record.workspaceID, store: desktop.localRunValues) && saved
        }
        return saved
    }

    func windowShouldClose(_ sender: NSWindow) -> Bool { desktop.shouldClose(record.id) }
    func windowWillClose(_ notification: Notification) { desktop.didClose(record.id) }
    func windowDidMiniaturize(_ notification: Notification) { desktop.didMinimize(record.id) }
    func windowDidMove(_ notification: Notification) { desktop.geometryChanged() }
    func windowDidResize(_ notification: Notification) {
        buttonLine?.place()
        desktop.geometryChanged()
    }
    func windowDidExitFullScreen(_ notification: Notification) { buttonLine?.place() }
}

/// Keeps a workspace window's buttons on the middle line of its title strip,
/// level with the workspace switcher, as drawn in Pen (C28). AppKit puts them
/// back on its own title bar's line whenever it lays that bar out, so a move
/// of any of them moves them again.
@MainActor
final class WindowButtonLine: NSObject {
    private weak var window: NSWindow?
    /// The line, in points under the window's top.
    private let middle: CGFloat
    private static let kinds: [NSWindow.ButtonType] = [.closeButton, .miniaturizeButton, .zoomButton]

    init(window: NSWindow, middle: CGFloat) {
        self.window = window
        self.middle = middle
        super.init()
        for kind in Self.kinds {
            guard let button = window.standardWindowButton(kind) else { continue }
            button.postsFrameChangedNotifications = true
            NotificationCenter.default.addObserver(self, selector: #selector(buttonMoved), name: NSView.frameDidChangeNotification, object: button)
        }
        place()
    }

    @objc private func buttonMoved(_ notification: Notification) { place() }

    /// Moves each button whose middle is off the line. In full screen they
    /// stay where AppKit shows them, over the menu bar.
    func place() {
        guard let window, !window.styleMask.contains(.fullScreen) else { return }
        for kind in Self.kinds {
            guard let button = window.standardWindowButton(kind), let bar = button.superview else { continue }
            let line = bar.convert(NSPoint(x: 0, y: window.frame.height - middle), from: nil).y
            let y = (line - button.frame.height / 2).rounded()
            // Only inside the title bar, where the button still takes clicks.
            guard abs(button.frame.minY - y) >= 0.5, y >= 0, y + button.frame.height <= bar.bounds.height else { continue }
            button.setFrameOrigin(NSPoint(x: button.frame.minX, y: y))
        }
    }
}

@MainActor
final class DesktopAppDelegate: NSObject, NSApplicationDelegate {
    let desktop: DesktopCoordinator
    /// The app's single Core process. Closing windows never stops it; quitting does.
    let core: CoreProcessSupervisor
    let coreHub: CoreHub
    let github: GitHubSession
    /// Enterprise servers next to github.com, with their Keychain tokens.
    let enterpriseServers: EnterpriseServers
    /// Sends run notifications; set once the app has launched.
    private var runNotifier: RunNotifier?

    override init() {
        let supervisor = CoreProcessSupervisor.bundled()
        let hub = CoreHub(provider: supervisor)
        core = supervisor
        coreHub = hub
        // One shared store: the Keychain is read once per launch.
        let credentials = CachingCredentialStore.keychain
        let api = GitHubRESTClient(baseURL: URL(string: "https://api.github.com")!, credentialStore: credentials)
        github = GitHubSession(
            deviceFlow: GitHubDeviceFlowClient(configuration: .runnirDesktop),
            credentials: credentials,
            api: api,
            openURL: { NSWorkspace.shared.open($0) }
        )
        enterpriseServers = EnterpriseServers.live()
        desktop = DesktopCoordinator(core: hub, github: github,
                                     presets: DispatchPresetLibrary(store: try? FileDispatchPresetStore.live()),
                                     favorites: WorkflowFavorites(store: try? FileWorkflowFavoritesStore.live()),
                                     repositoryFavorites: RepositoryFavorites(store: try? FileRepositoryFavoritesStore.live()),
                                     pullRequests: PullRequestsModel(store: try? FileDismissalStore.live(FileDismissalStore.pullRequestsFile)),
                                     watchedRuns: WatchedRunsModel(store: try? FileDismissalStore.live(FileDismissalStore.runsFile)),
                                     localRunValues: KeychainLocalRunValueStore(),
                                     inbox: NotificationInbox(store: try? FileNotificationInboxStore.live()))
        super.init()
        // The Core holds the token only while the user is signed in.
        hub.githubTokenProvider = { [github] in await github.currentToken() }
        github.onCredentialChange = { [hub] in hub.githubCredentialChanged() }
        github.tokenChecker = { [hub] token in await hub.checkGitHubToken(token) }
        github.tokenSetupLoader = { [hub] in await hub.gitHubTokenSetup() }
        hub.githubCredentialEpoch = { [github] in github.credentialEpoch }
        hub.onGitHubTokenRejected = { [github] epoch in await github.tokenWasRejected(epoch: epoch) }
        hub.enterpriseCredentialsProvider = { [enterpriseServers] in
            var out: [(server: GitHubServerRef, token: String)] = []
            for server in enterpriseServers.servers {
                if let token = await enterpriseServers.token(for: server.id) { out.append((server.ref, token)) }
            }
            return out
        }
        enterpriseServers.onChange = { [hub] in hub.githubCredentialChanged() }
        desktop.enterpriseServers = enterpriseServers
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        guard ProcessInfo.processInfo.environment["XCTestConfigurationFilePath"] == nil,
              NSClassFromString("XCTestCase") == nil else { return }
        desktop.start()
        let login = LaunchAtLogin()
        login.applyDefaultAtLaunch()
        desktop.launchAtLogin = login
        coreHub.startMonitoring()
        Task { [github] in await github.restore() }
        desktop.shortcuts.action = { [desktop] in desktop.showPullRequests() }
        desktop.shortcuts.applySettings()
        // Notifications from this Mac when pull request checks or local runs finish.
        let notifier = RunNotifier.live(inbox: desktop.inbox)
        notifier.showWorkspace = { [desktop] id, workspaceID in desktop.showLocalRunNotification(id, workspaceID: workspaceID) }
        notifier.delivered = { [coreHub] in coreHub.recordUsage(.asyncNotificationsDelivered) }
        runNotifier = notifier
        desktop.pullRequests.onChecksFinished = { [notifier] pr in notifier.notify(.checksFinished(pr)) }
        coreHub.onLocalRunFinished = { [notifier, desktop] run, folder in
            // The workspace's name as Runnir shows it; the folder's when it was closed.
            let name = desktop.snapshot.workspaces.first { $0.id == run.workspaceID }?.name ?? folder
            notifier.notify(.localRunFinished(run, workspaceName: name))
        }
        desktop.pullRequests.startPolling(hub: coreHub, isSignedIn: { [desktop] in desktop.isSignedIn })
        // Updates by a click (B50): a release, alpha or beta build asks GitHub
        // at launch and every few hours; dev and local builds never do.
        let version = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String
        let bundleURL = Bundle.main.bundleURL
        let updates = UpdateCenter(build: .current, current: version.flatMap(UpdateVersion.init),
                                   feed: GitHubUpdateFeed(appVersion: version ?? "unknown"),
                                   installer: BundleUpdateInstaller(bundleURL: bundleURL, signer: UpdateSignature.running()),
                                   block: { BundleUpdateInstaller.block(for: bundleURL) })
        updates.quit = { NSApp.terminate(nil) }
        if updates.isEnabled {
            desktop.updates = updates
            updates.startAutomaticChecks()
        }
        // The user's runs across repositories, asked again when what is watched changes.
        desktop.watchedRuns.repositories = { [desktop] in desktop.watchedRepositories }
        desktop.watchedRuns.startPolling(hub: coreHub, isSignedIn: { [desktop] in desktop.isSignedIn })
        // A failed start shows up as the hub's status, with a restart offer in each window.
        Task { [core] in _ = try? await core.start() }
    }

    /// What macOS no longer holds of the notifications it showed was closed
    /// there, which reads it here too.
    func applicationDidBecomeActive(_ notification: Notification) {
        Task { [runNotifier] in await runNotifier?.reconcile() }
    }

    func applicationWillTerminate(_ notification: Notification) {
        core.terminateImmediately()
        desktop.updates?.finishOnQuit()
        desktop.reopenAfterQuitIfAsked()
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }
    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        // AppKit's flag counts the menu bar item's window, so it is always
        // true; only windows on screen that can be main count.
        desktop.handleReopen(hasVisibleWindows: DesktopCoordinator.hasWindowOnScreen(sender.windows))
        return false
    }
    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        guard desktop.quitAsks else { return desktop.prepareToQuit() ? .terminateNow : quitCancelled() }
        // Unsaved edits and local runs are asked about in Runnir's own
        // dialog, and saving goes through the Core; quitting waits for both.
        Task { @MainActor in
            let quits = await desktop.confirmQuitting()
            if !quits { _ = quitCancelled() }
            sender.reply(toApplicationShouldTerminate: quits)
        }
        return .terminateLater
    }

    /// Quitting stops here; an update asked for by Update waits for the next
    /// click.
    private func quitCancelled() -> NSApplication.TerminateReply {
        desktop.updates?.quitCancelled()
        desktop.quitWasCancelled()
        return .terminateCancel
    }
}

// MARK: MCP

extension DesktopCoordinator: McpDesktop {
    var mcpWorkspaces: [WorkspaceRecord] { snapshot.workspaces }
    var mcpActionsAllowed: Bool { McpSettings.allowActions }
    var mcpHub: CoreHub? { core }

    func mcpIsOpen(_ workspaceID: UUID) -> Bool { openCount(workspaceID) > 0 }

    func mcpClaim(_ requestID: String) async -> Bool { await core?.claimMcpRequest(id: requestID) ?? false }

    func mcpShowLocalRun(windowID: UUID) {
        windows[windowID]?.navigate(to: .localRuns)
    }

    func mcpContext(for workspace: WorkspaceRecord, front: Bool) async -> Result<McpWorkspaceContext, McpRefusal> {
        guard let core else { return .failure(McpRefusal("Runnir Core is not running.")) }
        guard !isLoading else { return .failure(McpRefusal("Runnir is still starting. Try again in a moment.")) }
        if openCount(workspace.id) == 0 {
            openRegistered(workspace)
            guard openCount(workspace.id) > 0 else {
                if notice?.reopens == true { return .failure(McpRefusal(Self.replacedOnDiskRefusal)) }
                return .failure(McpRefusal("Runnir could not open \(workspace.name): its folder needs access again. Choose Locate in Runnir, then try again."))
            }
        }
        guard let windowID = windows.first(where: { $0.value.record.workspaceID == workspace.id })?.key else {
            return .failure(McpRefusal("Runnir could not open \(workspace.name)."))
        }
        if front {
            NSApp.activate()
            windows[windowID]?.window?.makeKeyAndOrderFront(nil)
        }
        // The Core reads the workflows once the window attached the workspace.
        for _ in 0..<300 {
            if let session = core.session(for: workspace.id) {
                switch session.phase {
                case .ready:
                    return .success(McpWorkspaceContext(windowID: windowID, workflows: session.workflows,
                                                        repositoryID: session.coreID ?? "", branch: session.branch))
                case .failed(let reason):
                    return .failure(McpRefusal("Runnir could not read \(workspace.name): \(reason)"))
                default:
                    break
                }
            }
            try? await Task.sleep(for: .milliseconds(100))
        }
        return .failure(McpRefusal("Runnir did not finish reading \(workspace.name) in time. Try again."))
    }

    func mcpEnvironments(for workspaceID: UUID) async -> [String]? {
        await core?.environments(workspaceID: workspaceID)
    }
}
