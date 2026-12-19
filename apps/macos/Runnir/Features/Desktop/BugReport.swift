import AppKit
import SwiftUI
import UniformTypeIdentifiers

/// A bug report for Runnir's public repository: the sections of
/// .github/ISSUE_TEMPLATE/bug_report.md with the environment filled in.
/// Nothing from the user's repositories, paths or accounts goes in it.
struct BugReportDraft: Equatable {
    static let newIssue = ProjectLink.url.appending(path: "issues/new")

    let appVersion: String
    let coreVersion: String?
    let macOSVersion: String
    let architecture: String
    /// A crash report's summary the user attached, for the template's optional section.
    var crashSummary: CrashSummary? = nil

    /// Longer addresses are not opened: GitHub and browsers refuse them.
    static let maximumURLLength = 8_000

    static func current(coreVersion: String?, bundle: Bundle = .main) -> BugReportDraft {
        let info = bundle.infoDictionary ?? [:]
        let version = info["CFBundleShortVersionString"] as? String ?? "unknown"
        let build = info["CFBundleVersion"] as? String
        let os = ProcessInfo.processInfo.operatingSystemVersion
        #if arch(arm64)
        let architecture = "arm64"
        #else
        let architecture = "x86_64"
        #endif
        return BugReportDraft(appVersion: build.map { "\(version) (\($0))" } ?? version, coreVersion: coreVersion,
                              macOSVersion: "\(os.majorVersion).\(os.minorVersion)", architecture: architecture)
    }

    var title: String { "[Bug] " }

    /// The environment lines, as the template names them.
    var environment: [String] {
        ["- Runnir version/build: \(appVersion)",
         "- Core version (if known): \(coreVersion ?? "unknown")",
         "- macOS major/minor version: \(macOSVersion)",
         "- Architecture (arm64/amd64): \(architecture)"]
    }

    var body: String {
        """
        ## Summary

        Describe the problem without repository names, source code, workflow YAML, logs, secrets or personal data.

        ## Steps To Reproduce

        Use a minimal synthetic example or describe UI actions. Do not paste private project content.

        ## Expected And Actual Behavior

        Expected:

        Actual:

        ## Environment

        \(environment.joined(separator: "\n"))

        \(diagnosticSection)## Privacy Check

        - [ ] I reviewed this report and removed repository content, secrets and personal data.
        - [ ] I understand that this issue and my GitHub identity will be public.

        For suspected security vulnerabilities, follow SECURITY.md instead of publishing details here.
        """
    }

    /// The template's optional section with the summary, or nothing.
    private var diagnosticSection: String {
        guard let crashSummary else { return "" }
        return "## Optional Sanitized Diagnostic Summary\n\n```text\n\(crashSummary.text)\n```\n\n"
    }

    /// The title and body, to paste into an issue by hand.
    var copyText: String { "\(title)\n\n\(body)" }

    /// The new-issue page with title and body filled in.
    var url: URL { Self.issueURL([URLQueryItem(name: "title", value: title), URLQueryItem(name: "body", value: body)]) }

    var urlIsTooLong: Bool { url.absoluteString.count > Self.maximumURLLength }

    /// The new-issue page with the title only, for a report pasted by hand.
    var emptyIssueURL: URL { Self.issueURL([URLQueryItem(name: "title", value: title)]) }

    /// `URLComponents` leaves "+" as it is in a query, which GitHub reads as a space.
    private static func issueURL(_ items: [URLQueryItem]) -> URL {
        var components = URLComponents(url: newIssue, resolvingAgainstBaseURL: false)!
        components.queryItems = items
        components.percentEncodedQuery = components.percentEncodedQuery?.replacingOccurrences(of: "+", with: "%2B")
        return components.url!
    }
}

/// Shows what a bug report will contain before it opens on GitHub, and
/// attaches the summary of a crash report the user chooses.
struct BugReportSheet: View {
    @State var draft: BugReportDraft
    /// Why the chosen file was not attached.
    @State private var refusal: String?
    /// The browser did not open the draft.
    @State private var browserFailed = false
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Report a Bug").font(.system(size: 15, weight: .semibold))
            Text("Runnir opens a draft of a new issue in its public GitHub repository in your browser, with these details filled in. They travel in the page's address, so GitHub receives them when the page opens and your browser history keeps them, even if you never submit. Once you submit, the issue and your GitHub name are public.")
                .font(.system(size: 12)).foregroundStyle(RunnirTheme.secondaryForeground).fixedSize(horizontal: false, vertical: true)
            VStack(alignment: .leading, spacing: 4) {
                ForEach(draft.environment, id: \.self) { line in
                    Text(line).font(.system(size: 12, design: .monospaced)).textSelection(.enabled)
                }
            }
            .padding(10).frame(maxWidth: .infinity, alignment: .leading)
            .background(RunnirTheme.surface, in: RoundedRectangle(cornerRadius: 6))
            if let summary = draft.crashSummary {
                VStack(alignment: .leading, spacing: 6) {
                    HStack {
                        Text("Crash report summary").font(.system(size: 12, weight: .semibold))
                        Spacer()
                        Button("Remove") { draft.crashSummary = nil }.buttonStyle(DesignButtonStyle())
                    }
                    ScrollView {
                        Text(summary.text).font(.system(size: 11, design: .monospaced)).textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .frame(maxHeight: 160).padding(10)
                    .background(RunnirTheme.surface, in: RoundedRectangle(cornerRadius: 6))
                }
            }
            if let refusal { note(refusal) }
            if draft.urlIsTooLong {
                note("This report is too long for a link. Copy it, open an empty issue and paste it there.")
            } else if browserFailed {
                note("Runnir could not open your browser. Copy the report and paste it into a new issue on GitHub.")
            }
            Text("Describe the problem there without repository names, code, logs or secrets. Security problems go through SECURITY.md, not a public issue.")
                .font(.system(size: 12)).foregroundStyle(RunnirTheme.secondaryForeground).fixedSize(horizontal: false, vertical: true)
            HStack {
                Button("Copy Details") { copy(draft.environment.joined(separator: "\n")) }
                Button("Attach a Crash Report...") { attachCrashReport() }
                    .help("Choose a crash report of Runnir in Library › Logs › DiagnosticReports")
                Spacer()
            }
            .buttonStyle(DesignButtonStyle())
            HStack {
                if draft.urlIsTooLong || browserFailed {
                    Button("Copy Report") { copy(draft.copyText) }
                }
                Spacer()
                Button("Cancel", role: .cancel) { dismiss() }.keyboardShortcut(.cancelAction)
                if draft.urlIsTooLong {
                    Button("Open Empty Issue") { open(draft.emptyIssueURL) }
                }
                Button("Open Draft on GitHub") { open(draft.url) }
                    .keyboardShortcut(.defaultAction)
                    .buttonStyle(DesignButtonStyle(primary: true))
                    .disabled(draft.urlIsTooLong)
            }
            .buttonStyle(DesignButtonStyle())
        }
        .padding(20).frame(width: 520)
        .countsUsage(.overlayAppBugReport)
    }

    private func note(_ text: String) -> some View {
        Text(text).font(.system(size: 12)).foregroundStyle(RunnirTheme.warning).fixedSize(horizontal: false, vertical: true)
    }

    private func copy(_ text: String) {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(text, forType: .string)
    }

    /// Opens the page; the sheet stays with Copy Report when the browser does not take it.
    private func open(_ url: URL) {
        openURL(url) { accepted in
            if accepted { dismiss() } else { browserFailed = true }
        }
    }

    private func attachCrashReport() {
        let panel = NSOpenPanel()
        panel.allowsMultipleSelection = false
        panel.canChooseDirectories = false
        panel.allowedContentTypes = [UTType(filenameExtension: "ips") ?? .data]
        panel.directoryURL = FileManager.default.homeDirectoryForCurrentUser.appending(path: "Library/Logs/DiagnosticReports")
        panel.message = "Choose a crash report of Runnir. Only a summary of listed fields is added to the report."
        guard panel.runModal() == .OK, let url = panel.url else { return }
        do {
            draft.crashSummary = try CrashSummary.make(contentsOf: url)
            refusal = nil
        } catch {
            draft.crashSummary = nil
            refusal = error.message
        }
    }
}
