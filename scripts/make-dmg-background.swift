// Draws the background of the disk image window: a steel-grey surface (Finder draws the icon labels black in every theme), an arrow
// from the app to the Applications shortcut and a line saying what to do.
// The window is 660 x 400 points; the PNG has 2x the pixels at 144 dpi.
//
// Usage: swift scripts/make-dmg-background.swift OUTPUT.png
import AppKit

guard CommandLine.arguments.count == 2 else {
    FileHandle.standardError.write(Data("usage: make-dmg-background.swift OUTPUT.png\n".utf8))
    exit(2)
}
let output = URL(fileURLWithPath: CommandLine.arguments[1])
let width = 660, height = 400, scale = 2

guard let bitmap = NSBitmapImageRep(
    bitmapDataPlanes: nil, pixelsWide: width * scale, pixelsHigh: height * scale, bitsPerSample: 8,
    samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0),
    let context = NSGraphicsContext(bitmapImageRep: bitmap)
else { fatalError("cannot create the image") }
bitmap.size = NSSize(width: width, height: height)
NSGraphicsContext.saveGraphicsState()
NSGraphicsContext.current = context
context.cgContext.scaleBy(x: CGFloat(scale), y: CGFloat(scale))

func color(_ hex: UInt32) -> NSColor {
    NSColor(srgbRed: CGFloat((hex >> 16) & 0xFF) / 255, green: CGFloat((hex >> 8) & 0xFF) / 255,
            blue: CGFloat(hex & 0xFF) / 255, alpha: 1)
}

NSGradient(starting: color(0x7C7C89), ending: color(0x686874))!
    .draw(in: NSRect(x: 0, y: 0, width: width, height: height), angle: 270)

// The arrow between the two icons, which sit at x 170 and x 490, y 190 from the top.
let arrowY = CGFloat(height) - 190
let arrow = NSBezierPath()
arrow.lineWidth = 5
arrow.lineCapStyle = .round
arrow.lineJoinStyle = .round
arrow.move(to: NSPoint(x: 262, y: arrowY))
arrow.line(to: NSPoint(x: 398, y: arrowY))
arrow.move(to: NSPoint(x: 376, y: arrowY + 20))
arrow.line(to: NSPoint(x: 398, y: arrowY))
arrow.line(to: NSPoint(x: 376, y: arrowY - 20))
color(0xF2F2F6).setStroke()
arrow.stroke()

let text = "Drag Runnir to Applications" as NSString
let attributes: [NSAttributedString.Key: Any] = [
    .font: NSFont.systemFont(ofSize: 15, weight: .medium),
    .foregroundColor: color(0xF2F2F6),
]
let size = text.size(withAttributes: attributes)
text.draw(at: NSPoint(x: (CGFloat(width) - size.width) / 2, y: 52), withAttributes: attributes)

NSGraphicsContext.restoreGraphicsState()
guard let png = bitmap.representation(using: .png, properties: [:]) else { fatalError("cannot encode the image") }
try png.write(to: output)
