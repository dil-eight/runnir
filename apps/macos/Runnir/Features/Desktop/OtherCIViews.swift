import SwiftUI

/// The request "I want <CI> support" as a new-issue draft for Runnir's public
/// repository. It carries the CI's name and the app version and nothing else:
/// no repository, owner, host or path.
struct CISupportRequest: Equatable {
    let ci: CoreOtherCI
    let appVersion: String

    static func current(_ ci: CoreOtherCI, bundle: Bundle = .main) -> CISupportRequest {
        CISupportRequest(ci: ci, appVersion: BugReportDraft.current(coreVersion: nil, bundle: bundle).appVersion)
    }

    var title: String { "[Feature] Support for \(ci.name)" }

    var body: String {
        """
        I want Runnir to support \(ci.name).

        - Runnir version: \(appVersion)
        """
    }

    var url: URL {
        var components = URLComponents(url: BugReportDraft.newIssue, resolvingAgainstBaseURL: false)!
        components.queryItems = [URLQueryItem(name: "title", value: title), URLQueryItem(name: "body", value: body)]
        return components.url!
    }
}

/// Another CI named in a repository that has no GitHub Actions workflows.
enum OtherCIWords {
    static func sentence(_ ci: CoreOtherCI) -> String {
        String(localized: "Looks like \(ci.name) is used here. Runnir only works with GitHub Actions for now.")
    }

    static func buttonTitle(_ ci: CoreOtherCI) -> String {
        String(localized: "I want \(ci.name) support")
    }
}

/// The button that opens the support request on GitHub, where the user reads
/// and sends it.
struct OtherCISupportButton: View {
    let ci: CoreOtherCI
    var primary = false
    @Environment(\.openURL) private var openURL

    var body: some View {
        Button(OtherCIWords.buttonTitle(ci)) { openURL(CISupportRequest.current(ci).url) }
            .buttonStyle(DesignButtonStyle(primary: primary))
            .help("Opens a request on Runnir's GitHub page. Only the name of the CI and the Runnir version are in it.")
    }
}

/// The sentence and the button, for screens that have no workspace actions.
struct OtherCINotice: View {
    let ci: CoreOtherCI

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(OtherCIWords.sentence(ci)).font(.system(size: 12)).foregroundStyle(RunnirTheme.secondaryForeground)
                .fixedSize(horizontal: false, vertical: true)
            OtherCISupportButton(ci: ci)
        }
        .accessibilityIdentifier("other-ci-\(ci.name)")
    }
}
