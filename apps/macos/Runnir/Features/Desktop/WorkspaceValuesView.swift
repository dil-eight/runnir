import AppKit
import SwiftUI

/// S16 Secrets and Variables: values for local runs of this workspace, kept
/// on this Mac in Keychain. Names come from the workflows; only values are
/// typed.
struct WorkspaceValuesView: View {
    @Environment(\.recordUsage) private var recordUsage
    @Bindable var model: WorkspaceValuesModel
    let workspaceID: UUID
    let session: RepositorySession
    let hub: CoreHub
    let store: any LocalRunValueStoring
    /// A sign-in brings GitHub's environments, so the list is asked again.
    var github: GitHubSession?
    @Environment(\.controlActiveState) private var activeState
    @State private var importOpen = false
    @State private var envFiles = EnvFiles.looking

    /// What the environments depend on: the workflows, and GitHub's for a
    /// job an expression places.
    private struct EnvironmentsQuestion: Equatable {
        let workflows: [CoreWorkflow]
        let connection: GitHubConnection?
    }

    /// The repository's .env files in the Import .env menu, as last listed.
    private enum EnvFiles: Equatable {
        case looking
        case listed([CoreRepositoryEnvFile])
        case unavailable
    }

    var body: some View {
        VStack(spacing: 0) {
            toolbar
            Divider()
            ScrollView {
                VStack(alignment: .leading, spacing: 22) {
                    Text(scope).font(.system(size: 12)).foregroundStyle(RunnirTheme.secondaryForeground)
                        .fixedSize(horizontal: false, vertical: true)
                    if let error = model.error {
                        message(error, symbol: "exclamationmark.triangle", tint: RunnirTheme.destructive)
                    }
                    if let summary = model.importSummary {
                        message(summary, symbol: "square.and.arrow.down", tint: RunnirTheme.secondaryForeground)
                    }
                    if model.secrets.isEmpty && model.variables.isEmpty && model.unused.isEmpty {
                        VStack(spacing: 6) {
                            Image(systemName: "key.slash").font(.system(size: 24)).foregroundStyle(RunnirTheme.mutedForeground)
                            Text(model.environment.map { "No job deploying to \($0) reads secrets or variables" }
                                 ?? "No workflow in this workspace reads secrets or variables").font(.system(size: 14, weight: .semibold))
                            Text("Names appear here when a workflow uses secrets.NAME or vars.NAME.")
                                .font(.system(size: 12)).foregroundStyle(RunnirTheme.secondaryForeground)
                        }
                        .frame(maxWidth: .infinity).padding(.vertical, 40)
                    }
                    table("SECRETS", rows: model.secrets)
                    table("VARIABLES", rows: model.variables)
                    table("SAVED, NOT USED BY ANY WORKFLOW", rows: model.unused, unused: true)
                    Text("Values stay on this Mac in Keychain and are used only for local runs. GitHub Actions secrets stay on GitHub.")
                        .font(.system(size: 12)).foregroundStyle(RunnirTheme.secondaryForeground)
                }
                .padding(24).frame(maxWidth: 960, alignment: .leading)
            }
        }
        .task(id: session.workflows) { await model.load(workspaceID: workspaceID, workflows: session.workflows, store: store) }
        // Apart from the rows, as the Core may ask GitHub.
        .task(id: EnvironmentsQuestion(workflows: session.workflows, connection: github?.connection)) {
            if let environments = await hub.environments(workspaceID: workspaceID) { model.update(environments: environments) }
        }
        // Values saved from Run Locally or another window of this workspace.
        .onReceive(NotificationCenter.default.publisher(for: .localRunValuesChanged).receive(on: RunLoop.main)) { note in
            guard note.userInfo?["workspaceID"] as? UUID == workspaceID else { return }
            Task { await model.load(workspaceID: workspaceID, workflows: session.workflows, store: store) }
        }
        .onDisappear { model.hideSecrets() }
        .onChange(of: activeState) { _, state in
            if state != .key { model.hideSecrets() }
        }
    }

    private var toolbar: some View {
        HStack(spacing: 10) {
            if !model.environments.isEmpty { environmentPicker }
            Spacer()
            Button { importOpen.toggle() } label: {
                HStack(spacing: 6) {
                    Text("Import .env")
                    Image(systemName: "chevron.down").font(.system(size: 9, weight: .semibold))
                        .foregroundStyle(RunnirTheme.secondaryForeground)
                        .rotationEffect(.degrees(importOpen ? 180 : 0))
                }
            }
            .buttonStyle(DesignButtonStyle(open: importOpen))
            .help("Fill values from a .env file of this repository or one you choose; nothing is saved until you press Save")
            .dropdown(isPresented: $importOpen) { importMenu }
            // Listed again at every opening: a file may have come or gone.
            .task(id: importOpen) { if importOpen { await listEnvFiles() } }
            Button("Revert") { model.revert() }.disabled(!model.isDirty)
            Button("Save") { Task { _ = await model.save(workspaceID: workspaceID, store: store) } }
                .buttonStyle(DesignButtonStyle(primary: true)).keyboardShortcut("s").disabled(!model.isDirty)
        }
        .buttonStyle(DesignButtonStyle()).padding(.horizontal, 24).frame(height: 52)
    }

    /// What the set shown is for.
    private var scope: String {
        guard let environment = model.environment else {
            return model.environments.isEmpty ? String(localized: "Values for local runs, kept in Keychain on this Mac.")
                : String(localized: "Every job gets these values, unless its environment sets its own. Kept in Keychain on this Mac.")
        }
        if model.staleEnvironments.contains(environment) {
            return String(localized: "No workflow deploys to \(environment) any more. Its saved values stay until you forget them.")
        }
        switch (model.namedByJobs.contains(environment), model.pickedByExpression) {
        case (true, true):
            return String(localized: "Jobs with environment: \(environment) get these values, and so do jobs whose environment an expression picks when you run them with \(environment)'s. A name left empty here gets the Repository's value.")
        case (false, true):
            return String(localized: "Jobs whose environment an expression picks get these values when you run them with \(environment)'s. A name left empty here gets the Repository's value, as on GitHub.")
        default:
            return String(localized: "Jobs with environment: \(environment) get these values. A name left empty here gets the Repository's value, as on GitHub.")
        }
    }

    /// The Repository's values and each environment's, a dot on a set in
    /// which some job would get an empty value.
    private var environmentPicker: some View {
        HStack(spacing: 2) {
            segment(nil, title: "Repository")
            ForEach(model.environments, id: \.self) { segment($0, title: $0) }
        }
        .padding(2)
        .background(RunnirTheme.secondary, in: RoundedRectangle(cornerRadius: 7))
    }

    private func segment(_ environment: String?, title: String) -> some View {
        let chosen = model.environment == environment
        let stale = environment.map { model.staleEnvironments.contains($0) } ?? false
        return Button { model.select(environment) } label: {
            HStack(spacing: 6) {
                Text(title).font(.system(size: 12, weight: chosen ? .medium : .regular))
                    .foregroundStyle(chosen ? RunnirTheme.foreground : stale ? RunnirTheme.mutedForeground : RunnirTheme.secondaryForeground)
                if model.incomplete.contains(environment) {
                    Circle().fill(RunnirTheme.warning).frame(width: 6, height: 6)
                }
            }
            .padding(.horizontal, 10).frame(height: 23)
            .background(chosen ? RunnirTheme.selected : .clear, in: RoundedRectangle(cornerRadius: 5))
            .contentShape(Rectangle())
        }
        .buttonStyle(.hit)
        .accessibilityAddTraits(chosen ? .isSelected : [])
        .accessibilityValue(model.incomplete.contains(environment) ? "Some values missing" : "")
    }

    @ViewBuilder private func table(_ title: LocalizedStringKey, rows: [WorkspaceValuesModel.Row], unused: Bool = false) -> some View {
        if !rows.isEmpty {
            VStack(alignment: .leading, spacing: 8) {
                SectionLabel(title: title)
                VStack(spacing: 0) {
                    ForEach(rows) { row in
                        WorkspaceValueRow(model: model, row: row, unused: unused) {
                            Task { await model.reveal(row.key, workspaceID: workspaceID, store: store, ask: OwnerConfirmation.ask(reason:)) }
                        } copy: {
                            guard let value = await model.valueToCopy(row.key, workspaceID: workspaceID, store: store,
                                                                      ask: OwnerConfirmation.ask(reason:)) else { return false }
                            ValuePasteboard.copy(value, secret: row.key.kind == .secret)
                            return true
                        }
                        if row.id != rows.last?.id { Divider() }
                    }
                }
                .background(RunnirTheme.surface, in: RoundedRectangle(cornerRadius: 6))
                .overlay(RoundedRectangle(cornerRadius: 6).stroke(RunnirTheme.border))
            }
        }
    }

    private func message(_ text: String, symbol: String, tint: Color) -> some View {
        Label(text, systemImage: symbol).font(.system(size: 12)).foregroundStyle(tint)
            .fixedSize(horizontal: false, vertical: true).textSelection(.enabled)
    }

    /// S16's Import .env menu: the repository's .env files, then any file.
    private var importMenu: some View {
        DropdownList(minWidth: 300) {
            DropdownHeader("In this repository")
            switch envFiles {
            case .looking:
                DropdownNote("Looking for .env files…")
            case .unavailable:
                DropdownNote("Runnir Core is not ready. Try again in a moment.")
            case .listed(let files) where files.isEmpty:
                DropdownNote("No .env files in this repository.")
            case .listed(let files):
                ForEach(files, id: \.path) { file in
                    DropdownItem(verbatim: file.path, systemImage: "doc.text", detail: file.ignored ? "ignored by Git" : nil, monospaced: true) {
                        importFile(URL(fileURLWithPath: session.path).appending(path: file.path, directoryHint: .notDirectory))
                    }
                }
            }
            DropdownDivider()
            DropdownItem("Choose File…", systemImage: "folder", action: chooseFile)
            DropdownNote("Templates (.sample, .example) and node_modules are left out. Nothing is saved until you press Save.")
        }
        .frame(width: 300)
    }

    private func listEnvFiles() async {
        if let files = await hub.envFiles(workspaceID: workspaceID) {
            envFiles = .listed(files)
        } else if envFiles == .looking {
            envFiles = .unavailable
        }
    }

    private func chooseFile() {
        let panel = NSOpenPanel()
        panel.message = String(localized: "Choose a .env file to fill values from. Nothing is saved until you press Save.")
        panel.canChooseDirectories = false
        panel.allowsMultipleSelection = false
        panel.showsHiddenFiles = true
        panel.directoryURL = URL(fileURLWithPath: session.path)
        guard panel.runModal() == .OK, let url = panel.url else { return }
        importFile(url)
    }

    private func importFile(_ url: URL) {
        Task {
            switch await hub.readEnvFile(url: url) {
            case .read(let file):
                model.apply(file)
                recordUsage?(.actionSecretsImportEnv)
            case .failed(let reason): model.showImportFailure(reason)
            }
        }
    }
}

/// One name and its value field.
private struct WorkspaceValueRow: View {
    @Bindable var model: WorkspaceValuesModel
    let row: WorkspaceValuesModel.Row
    let unused: Bool
    let reveal: () -> Void
    /// Puts the value on the pasteboard; false when it put nothing.
    let copy: () async -> Bool
    @State private var copied = false

    var body: some View {
        let key = row.key
        let forgotten = model.removals.contains(key)
        let edited = model.edits[key] != nil
        let missing = !row.saved && !edited && row.needed
        HStack(alignment: .center, spacing: 14) {
            VStack(alignment: .leading, spacing: 3) {
                Text(key.name).font(.system(size: 13, design: .monospaced)).textSelection(.enabled)
                Text(caption(missing: missing, edited: edited, forgotten: forgotten)).font(.system(size: 11))
                    .foregroundStyle(missing && !unused ? RunnirTheme.warning : edited ? RunnirTheme.primary : RunnirTheme.secondaryForeground)
                    .lineLimit(1)
            }
            .frame(width: 300, alignment: .leading)
            if unused {
                Text(key.kind == .secret ? "Secret" : "Variable").font(.system(size: 12)).foregroundStyle(RunnirTheme.secondaryForeground)
                Spacer()
            } else {
                field(key: key, missing: missing, edited: edited)
            }
            HStack(spacing: 4) {
                if !unused && !forgotten && (row.saved || edited) {
                    copyButton(key: key, edited: edited)
                }
                if row.saved && forgotten {
                    Button("Undo") { model.undoForget(key) }
                } else if row.saved {
                    Button { model.forget(key) } label: { Image(systemName: "trash") }
                        .help("Forget the saved value when you press Save")
                }
            }
            .frame(width: 72, alignment: .trailing)
        }
        .buttonStyle(DesignButtonStyle(compact: true)).padding(.horizontal, 14).padding(.vertical, 10)
    }

    @ViewBuilder private func field(key: LocalRunValueKey, missing: Bool, edited: Bool) -> some View {
        let binding = Binding(get: { model.text(for: key) }, set: { model.setText($0, for: key) })
        let concealed = key.kind == .secret && model.shown[key] == nil
        let placeholder = concealed && row.saved ? "••••••••••••" : row.inherited && !row.saved ? String(localized: "The Repository's value") : String(localized: "Value")
        ValueField(placeholder: placeholder, text: binding, secure: concealed,
                   border: missing ? RunnirTheme.warning : edited ? RunnirTheme.primary : nil) {
            if key.kind == .secret && row.saved && !edited {
                if model.shown[key] == nil {
                    Button(action: reveal) { Image(systemName: "eye") }.handPointer().buttonStyle(.borderless)
                        .help("Show the saved value (Touch ID or your password)")
                } else {
                    Button { model.hideSecrets() } label: { Image(systemName: "eye.slash") }.handPointer().buttonStyle(.borderless)
                        .help("Hide the value")
                }
            }
        }
    }

    /// Copies what the field holds, or a hidden saved secret after Touch ID;
    /// a check mark says it is on the pasteboard.
    private func copyButton(key: LocalRunValueKey, edited: Bool) -> some View {
        let asks = key.kind == .secret && !edited && model.shown[key] == nil
        return Button {
            Task {
                guard await copy() else { return }
                copied = true
                try? await Task.sleep(for: .seconds(1.5))
                copied = false
            }
        } label: {
            Image(systemName: copied ? "checkmark" : "doc.on.doc")
        }
        .help(asks ? "Copy the saved value (Touch ID or your password)" : "Copy the value")
        .accessibilityLabel(copied ? "Copied" : "Copy the value")
    }

    private func caption(missing: Bool, edited: Bool, forgotten: Bool) -> String {
        if forgotten { return String(localized: "Forgotten when you press Save") }
        if model.refused.contains(row.key) { return String(localized: "Keychain refused access") }
        if unused { return "not used by any workflow" }
        let readers = row.workflows.joined(separator: ", ")
        if edited { return String(localized: "Edited · \(readers)") }
        if missing { return String(localized: "Missing · \(readers)") }
        if row.inherited && !row.saved { return String(localized: "From the Repository · \(readers)") }
        if !row.overriddenBy.isEmpty {
            let others = ListFormatter.localizedString(byJoining: row.overriddenBy)
            return row.overriddenBy.count == 1 ? String(localized: "\(readers) · \(others) sets its own")
                                               : String(localized: "\(readers) · \(others) set their own")
        }
        return readers
    }
}

/// A value input of Secrets and Variables and the Run Locally review: 32
/// points high and monospaced, its border saying missing or edited, with an
/// optional button inside at its end.
struct ValueField<Accessory: View>: View {
    let placeholder: String
    @Binding var text: String
    var secure = false
    var border: Color?
    @ViewBuilder var accessory: Accessory
    @State private var hidden = ValueInput.HiddenEnds()

    /// How far the edge behind which a long value goes on fades out.
    private static var fade: CGFloat { 14 }

    var body: some View {
        HStack(spacing: 6) {
            ValueInput(placeholder: placeholder, text: $text, secure: secure, hidden: $hidden)
                // A secret shown after Touch ID is another kind of AppKit field.
                .id(secure)
                // AppKit shows an edited value 2 points past each side of
                // the field; the mask keeps it inside, and where the value
                // goes on out of sight it fades instead of cutting a
                // character in half.
                .mask {
                    HStack(spacing: 0) {
                        LinearGradient(colors: [.clear, .black], startPoint: .leading, endPoint: .trailing)
                            .frame(width: hidden.leading ? Self.fade : 0)
                        Rectangle()
                        LinearGradient(colors: [.black, .clear], startPoint: .leading, endPoint: .trailing)
                            .frame(width: hidden.trailing ? Self.fade : 0)
                    }
                }
            accessory
        }
        .padding(.horizontal, 10)
        .frame(height: 32)
        .background(RunnirTheme.editor, in: RoundedRectangle(cornerRadius: 6))
        .overlay(RoundedRectangle(cornerRadius: 6).stroke(border ?? RunnirTheme.border))
    }
}

extension ValueField where Accessory == EmptyView {
    init(placeholder: String, text: Binding<String>, secure: Bool = false, border: Color? = nil) {
        self.init(placeholder: placeholder, text: text, secure: secure, border: border) { EmptyView() }
    }
}

/// The text input of a ValueField: an AppKit field, plain or secure, that
/// says which end of its value is out of sight, at rest or scrolled while
/// edited, so ValueField can fade that edge.
struct ValueInput: NSViewRepresentable {
    struct HiddenEnds: Equatable {
        var leading = false
        var trailing = false
    }

    let placeholder: String
    @Binding var text: String
    let secure: Bool
    @Binding var hidden: HiddenEnds

    static let font = NSFont.monospacedSystemFont(ofSize: 13, weight: .regular)

    func makeCoordinator() -> Coordinator { Coordinator(self) }

    func makeNSView(context: Context) -> NSTextField {
        let field: NSTextField = secure ? NSSecureTextField() : NSTextField()
        field.isBordered = false
        field.isBezeled = false
        field.drawsBackground = false
        field.focusRingType = .none
        field.font = Self.font
        field.textColor = .labelColor
        field.usesSingleLineMode = true
        field.lineBreakMode = .byClipping
        field.cell?.wraps = false
        field.cell?.isScrollable = true
        field.placeholderString = placeholder
        field.stringValue = text
        field.delegate = context.coordinator
        context.coordinator.watch(field)
        return field
    }

    func updateNSView(_ field: NSTextField, context: Context) {
        context.coordinator.parent = self
        // Disabled under a dialog, as the SwiftUI controls around it are.
        if field.isEnabled != context.environment.isEnabled { field.isEnabled = context.environment.isEnabled }
        if field.placeholderString != placeholder { field.placeholderString = placeholder }
        if let editor = field.currentEditor() as? NSTextView {
            if editor.string != text { editor.string = text }
        } else if field.stringValue != text {
            field.stringValue = text
        }
        DispatchQueue.main.async { context.coordinator.measure() }
    }

    func sizeThatFits(_ proposal: ProposedViewSize, nsView: NSTextField, context: Context) -> CGSize? {
        CGSize(width: proposal.width ?? 120, height: NSLayoutManager().defaultLineHeight(for: Self.font))
    }

    @MainActor final class Coordinator: NSObject, NSTextFieldDelegate {
        var parent: ValueInput
        private weak var field: NSTextField?
        private weak var clip: NSClipView?

        init(_ parent: ValueInput) { self.parent = parent }

        func watch(_ field: NSTextField) {
            self.field = field
            field.postsFrameChangedNotifications = true
            NotificationCenter.default.addObserver(self, selector: #selector(changed), name: NSView.frameDidChangeNotification, object: field)
            // Focus selects the value and a caret move may scroll it: the
            // field editor says both by changing its selection.
            NotificationCenter.default.addObserver(self, selector: #selector(selectionChanged),
                                                   name: NSTextView.didChangeSelectionNotification, object: nil)
        }

        func controlTextDidChange(_ note: Notification) {
            guard let field else { return }
            if parent.text != field.stringValue { parent.text = field.stringValue }
            watchEditor()
            measure()
        }

        func controlTextDidEndEditing(_ note: Notification) { measure() }

        @objc private func selectionChanged(_ note: Notification) {
            guard let editor = field?.currentEditor(), (note.object as AnyObject?) === editor else { return }
            watchEditor()
            DispatchQueue.main.async { self.measure() }
        }

        @objc private func changed(_ note: Notification) { measure() }

        /// The field editor scrolls in a clip view of its own.
        private func watchEditor() {
            guard let clip = field?.currentEditor()?.superview as? NSClipView, clip !== self.clip else { return }
            if let old = self.clip { NotificationCenter.default.removeObserver(self, name: NSView.boundsDidChangeNotification, object: old) }
            clip.postsBoundsChangedNotifications = true
            NotificationCenter.default.addObserver(self, selector: #selector(changed), name: NSView.boundsDidChangeNotification, object: clip)
            self.clip = clip
        }

        func measure() {
            guard let field else { return }
            var ends = HiddenEnds()
            if let editor = field.currentEditor() as? NSTextView, let clip = editor.superview as? NSClipView,
               let layout = editor.layoutManager, let container = editor.textContainer {
                ends.leading = clip.bounds.minX > 0.5
                ends.trailing = layout.usedRect(for: container).maxX - clip.bounds.maxX > 0.5
            } else {
                // At rest the value is drawn from its start.
                let drawn = field is NSSecureTextField ? String(repeating: "•", count: field.stringValue.count) : field.stringValue
                let width = (drawn as NSString).size(withAttributes: [.font: ValueInput.font]).width
                ends.trailing = width > (field.cell?.titleRect(forBounds: field.bounds).width ?? field.bounds.width)
            }
            if parent.hidden != ends { parent.hidden = ends }
        }
    }
}

/// Puts a copied value on the pasteboard. A secret also carries the
/// concealed type (nspasteboard.org) that clipboard managers read as "do not
/// keep in history".
enum ValuePasteboard {
    static let concealed = NSPasteboard.PasteboardType("org.nspasteboard.ConcealedType")

    static func copy(_ value: String, secret: Bool, to pasteboard: NSPasteboard = .general) {
        pasteboard.clearContents()
        pasteboard.setString(value, forType: .string)
        if secret { pasteboard.setString("", forType: concealed) }
    }
}
