import AppKit
import SwiftUI

/// The general pasteboard, for text the user asked to copy.
enum Clipboard {
    static func copy(_ text: String) {
        let pasteboard = NSPasteboard.general
        pasteboard.clearContents()
        pasteboard.setString(text, forType: .string)
    }
}

extension View {
    /// Text that comes from GitHub, Core or a tool and sits in an element that
    /// is not itself clickable: the user can select any of it and copy it.
    func copyable() -> some View { textSelection(.enabled) }
}

/// A small button that copies `text` and says so for a moment. For a block
/// the user will want whole: an error, a command, a log.
struct CopyButton: View {
    let text: String
    var help: LocalizedStringKey = "Copy"
    @State private var copied = false

    var body: some View {
        Button {
            Clipboard.copy(text)
            copied = true
            Task {
                try? await Task.sleep(for: .seconds(1.5))
                copied = false
            }
        } label: {
            Image(systemName: copied ? "checkmark" : "doc.on.doc").font(.system(size: 11))
                .frame(width: 22, height: 22).contentShape(Rectangle())
        }
        .buttonStyle(.hit)
        .help(help)
        .accessibilityLabel(copied ? Text("Copied") : Text("Copy"))
    }
}
