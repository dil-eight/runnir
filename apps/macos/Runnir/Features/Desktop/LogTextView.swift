import AppKit
import SwiftUI

/// Where the log text scrolls to. A new `serial` asks again for the same line.
struct LogFocus: Equatable {
    var line: Int64
    /// In the middle of the view; else at the end of the text.
    var centered: Bool
    var serial: Int
}

/// The text of a log, in one selectable text view: a drag selects across as
/// many lines as the user likes, and the standard copy takes the lines
/// without their numbers, which a ruler draws beside them. A list of one
/// text per line cannot be selected across rows.
struct LogTextView: NSViewRepresentable {
    let lines: [CoreLogLine]
    let wrap: Bool
    let matches: Set<Int64>
    let current: Int64?
    let focus: LogFocus?

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeNSView(context: Context) -> NSScrollView {
        let scroll = NSScrollView()
        scroll.drawsBackground = false
        scroll.hasVerticalScroller = true
        let textView = NSTextView(frame: NSRect(x: 0, y: 0, width: 400, height: 100))
        textView.isEditable = false
        textView.isSelectable = true
        textView.isRichText = false
        textView.drawsBackground = false
        textView.textContainerInset = NSSize(width: 6, height: 6)
        textView.isVerticallyResizable = true
        textView.minSize = NSSize(width: 0, height: 0)
        textView.maxSize = NSSize(width: CGFloat.greatestFiniteMagnitude, height: CGFloat.greatestFiniteMagnitude)
        textView.setAccessibilityLabel(String(localized: "Log"))
        scroll.documentView = textView
        let ruler = LogLineNumberRuler(scrollView: scroll, textView: textView)
        scroll.verticalRulerView = ruler
        scroll.hasVerticalRuler = true
        scroll.rulersVisible = true
        context.coordinator.ruler = ruler
        Self.configure(textView, in: scroll, wrap: wrap)
        context.coordinator.wrap = wrap
        return scroll
    }

    func updateNSView(_ scroll: NSScrollView, context: Context) {
        guard let textView = scroll.documentView as? NSTextView else { return }
        let coordinator = context.coordinator
        if coordinator.wrap != wrap {
            coordinator.wrap = wrap
            Self.configure(textView, in: scroll, wrap: wrap)
        }
        let content = Coordinator.Content(lines: lines, matches: matches, current: current)
        if coordinator.content != content {
            coordinator.content = content
            let built = Self.build(content)
            textView.textStorage?.setAttributedString(built.text)
            coordinator.starts = built.starts
            coordinator.ruler?.starts = built.starts
        }
        if let focus, focus.serial != coordinator.focusSerial {
            coordinator.focusSerial = focus.serial
            Self.scrollSoon(to: focus, in: scroll, textView: textView, coordinator: coordinator)
        }
    }

    final class Coordinator {
        struct Content: Equatable {
            let lines: [CoreLogLine]
            let matches: Set<Int64>
            let current: Int64?
        }
        var content: Content?
        var wrap: Bool?
        var focusSerial = -1
        var starts: [LogParagraph] = []
        weak var ruler: LogLineNumberRuler?
    }

    private static func configure(_ textView: NSTextView, in scroll: NSScrollView, wrap: Bool) {
        textView.isHorizontallyResizable = !wrap
        textView.autoresizingMask = wrap ? [.width] : []
        textView.textContainer?.widthTracksTextView = wrap
        textView.textContainer?.containerSize = NSSize(width: wrap ? scroll.contentSize.width : CGFloat.greatestFiniteMagnitude,
                                                       height: CGFloat.greatestFiniteMagnitude)
        scroll.hasHorizontalScroller = !wrap
        if wrap { textView.setFrameSize(NSSize(width: scroll.contentSize.width, height: textView.frame.height)) }
    }

    /// The attributed text of the lines, and where each line starts in it.
    static func build(_ content: Coordinator.Content) -> (text: NSAttributedString, starts: [LogParagraph]) {
        let font = NSFont.monospacedSystemFont(ofSize: 12, weight: .regular)
        let bold = NSFont.monospacedSystemFont(ofSize: 12, weight: .semibold)
        let out = NSMutableAttributedString()
        var starts: [LogParagraph] = []
        starts.reserveCapacity(content.lines.count)
        for line in content.lines {
            starts.append(LogParagraph(location: out.length, number: line.number))
            let text = (line.kind == .group ? "▸ \(line.text)" : line.text) + "\n"
            var attributes: [NSAttributedString.Key: Any] = [
                .font: line.kind == .group ? bold : font,
                .foregroundColor: NSColor(color(of: line.kind)),
            ]
            if let background = background(of: line, content) { attributes[.backgroundColor] = background }
            out.append(NSAttributedString(string: text, attributes: attributes))
        }
        return (out, starts)
    }

    private static func color(of kind: CoreLogLineKind) -> Color {
        switch kind {
        case .error: RunnirTheme.destructive
        case .warning: RunnirTheme.warning
        case .notice, .command: RunnirTheme.info
        case .debug: RunnirTheme.mutedForeground
        case .plain, .group, .endGroup: RunnirTheme.foreground
        }
    }

    private static func background(of line: CoreLogLine, _ content: Coordinator.Content) -> NSColor? {
        if line.number == content.current { return NSColor(RunnirTheme.warning.opacity(0.35)) }
        if content.matches.contains(line.number) { return NSColor(RunnirTheme.warning.opacity(0.15)) }
        return line.kind == .error ? NSColor(RunnirTheme.destructive.opacity(0.12)) : nil
    }

    /// After the layout that the new text needs: a view that has no size yet is asked again shortly.
    private static func scrollSoon(to focus: LogFocus, in scroll: NSScrollView, textView: NSTextView, coordinator: Coordinator,
                                   attempt: Int = 0) {
        DispatchQueue.main.asyncAfter(deadline: .now() + (attempt == 0 ? 0 : 0.05)) { [weak scroll, weak textView, weak coordinator] in
            guard let scroll, let textView, let coordinator, coordinator.focusSerial == focus.serial else { return }
            if scroll.contentView.bounds.height < 1, attempt < 10 {
                scrollSoon(to: focus, in: scroll, textView: textView, coordinator: coordinator, attempt: attempt + 1)
                return
            }
            Self.scroll(to: focus, in: scroll, textView: textView, starts: coordinator.starts)
        }
    }

    private static func scroll(to focus: LogFocus, in scroll: NSScrollView, textView: NSTextView, starts: [LogParagraph]) {
        guard let layout = textView.layoutManager, let container = textView.textContainer,
              let start = starts.first(where: { $0.number == focus.line }) else { return }
        layout.ensureLayout(for: container)
        let visible = scroll.contentView.bounds.height
        let total = layout.usedRect(for: container).height + textView.textContainerOrigin.y * 2
        let glyph = layout.glyphIndexForCharacter(at: min(start.location, max(0, (textView.string as NSString).length - 1)))
        let rect = layout.lineFragmentRect(forGlyphAt: glyph, effectiveRange: nil)
        let y = focus.centered ? rect.midY + textView.textContainerOrigin.y - visible / 2 : total - visible
        scroll.contentView.scroll(to: NSPoint(x: scroll.contentView.bounds.origin.x, y: min(max(0, y), max(0, total - visible))))
        scroll.reflectScrolledClipView(scroll.contentView)
    }
}

/// Where a log line starts in the text view's string.
struct LogParagraph: Equatable {
    let location: Int
    let number: Int64
}

/// The line numbers beside the text. Wrapped lines carry the number of their
/// first row only, and none of it is part of what is copied.
final class LogLineNumberRuler: NSRulerView {
    var starts: [LogParagraph] = [] {
        didSet {
            let digits = String(starts.last?.number ?? 0).count
            ruleThickness = CGFloat(max(digits, 2)) * 7.5 + 16
            needsDisplay = true
        }
    }
    private weak var textView: NSTextView?
    nonisolated(unsafe) private var observer: NSObjectProtocol?

    init(scrollView: NSScrollView, textView: NSTextView) {
        self.textView = textView
        super.init(scrollView: scrollView, orientation: .verticalRuler)
        clientView = textView
        ruleThickness = 32
        scrollView.contentView.postsBoundsChangedNotifications = true
        observer = NotificationCenter.default.addObserver(forName: NSView.boundsDidChangeNotification, object: scrollView.contentView,
                                                          queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.needsDisplay = true }
        }
    }

    required init(coder: NSCoder) { fatalError("init(coder:) is not used") }

    deinit { if let observer { NotificationCenter.default.removeObserver(observer) } }

    override func drawHashMarksAndLabels(in rect: NSRect) {
        guard let textView, let layout = textView.layoutManager, let container = textView.textContainer,
              let visible = scrollView?.contentView.bounds else { return }
        let attributes: [NSAttributedString.Key: Any] = [
            .font: NSFont.monospacedSystemFont(ofSize: 12, weight: .regular),
            .foregroundColor: NSColor(RunnirTheme.mutedForeground),
        ]
        let glyphs = layout.glyphRange(forBoundingRect: visible, in: container)
        layout.enumerateLineFragments(forGlyphRange: glyphs) { fragment, _, _, lineGlyphs, _ in
            let location = layout.characterRange(forGlyphRange: lineGlyphs, actualGlyphRange: nil).location
            guard let number = self.number(startingAt: location) else { return }
            let label = NSAttributedString(string: String(number), attributes: attributes)
            let point = self.convert(NSPoint(x: 0, y: fragment.minY + textView.textContainerOrigin.y), from: textView)
            label.draw(at: NSPoint(x: self.ruleThickness - label.size().width - 8, y: point.y))
        }
    }

    /// The number of the line that starts at `location`, nil inside a line.
    private func number(startingAt location: Int) -> Int64? {
        var low = 0
        var high = starts.count - 1
        while low <= high {
            let middle = (low + high) / 2
            if starts[middle].location == location { return starts[middle].number }
            if starts[middle].location < location { low = middle + 1 } else { high = middle - 1 }
        }
        return nil
    }
}
