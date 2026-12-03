import AppKit
import Foundation
import SwiftUI
import Testing
@testable import Runnir

@MainActor
@Suite("Log text view")
struct LogTextViewTests {
    private func line(_ number: Int64, _ text: String, _ kind: CoreLogLineKind = .plain) -> CoreLogLine {
        CoreLogLine(number: number, text: text, kind: kind, stepNumber: 1)
    }

    @Test func theTextHoldsEveryLineWithoutItsNumber() {
        let content = LogTextView.Coordinator.Content(
            lines: [line(7, "first"), line(8, "second line", .error), line(9, "last")], matches: [], current: nil)
        let built = LogTextView.build(content)
        #expect(built.text.string == "first\nsecond line\nlast\n")
        #expect(built.starts == [LogParagraph(location: 0, number: 7), LogParagraph(location: 6, number: 8),
                                 LogParagraph(location: 18, number: 9)])
    }

    @Test func aMatchAndTheCurrentMatchAreMarked() {
        let content = LogTextView.Coordinator.Content(
            lines: [line(1, "a"), line(2, "b"), line(3, "c")], matches: [2, 3], current: 3)
        let text = LogTextView.build(content).text
        #expect(text.attribute(.backgroundColor, at: 0, effectiveRange: nil) == nil)
        #expect(text.attribute(.backgroundColor, at: 2, effectiveRange: nil) != nil)
        let match = text.attribute(.backgroundColor, at: 2, effectiveRange: nil) as? NSColor
        let current = text.attribute(.backgroundColor, at: 4, effectiveRange: nil) as? NSColor
        #expect(match != nil && current != nil && match != current)
    }

    @Test func aGroupLineKeepsItsMarkerAndNoLineIsLost() {
        let lines = (1...100).map { line(Int64($0), "line \($0)", $0 % 10 == 0 ? .group : .plain) }
        let built = LogTextView.build(.init(lines: lines, matches: [], current: nil))
        #expect(built.starts.count == 100)
        #expect(built.text.string.split(separator: "\n").count == 100)
        #expect(built.text.string.contains("▸ line 10\n"))
    }

    /// A drag over several lines selects them all, and Copy takes their text
    /// without the line numbers: the reason the log is one text view.
    @Test func selectingEveryLineAndCopyingGivesTheLogText() async throws {
        let lines = (1...40).map { line(Int64($0), "output \($0)") }
        let view = LogTextView(lines: lines, wrap: true, matches: [], current: nil, focus: nil)
        let host = NSHostingView(rootView: view.frame(width: 500, height: 200))
        host.frame = NSRect(x: 0, y: 0, width: 500, height: 200)
        let window = NSWindow(contentRect: host.frame, styleMask: [.titled], backing: .buffered, defer: false)
        window.contentView = host
        host.layoutSubtreeIfNeeded()
        try await Task.sleep(for: .milliseconds(300))
        host.layoutSubtreeIfNeeded()

        func find(_ view: NSView) -> NSTextView? {
            if let text = view as? NSTextView { return text }
            for child in view.subviews { if let found = find(child) { return found } }
            return nil
        }
        let textView = try #require(find(host))
        #expect(textView.isSelectable && !textView.isEditable)
        textView.selectAll(nil)
        #expect(textView.selectedRange().length == textView.string.count)
        let saved = NSPasteboard.general.string(forType: .string)
        textView.copy(nil)
        let copied = NSPasteboard.general.string(forType: .string)
        #expect(copied == lines.map(\.text).joined(separator: "\n") + "\n")
        if let saved { Clipboard.copy(saved) }
    }
}
