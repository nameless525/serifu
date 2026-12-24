// Draws what lies behind the icons in the disk image: `swift background.swift out.tiff`.
// Finder writes the names under the icons in black or in white, as the Mac is set, and nobody can tell it
// which. So the ground is a middle tone on which both can be read.
import SwiftUI

let size = CGSize(width: 600, height: 420)
let space = CGColorSpace(name: CGColorSpace.sRGB)!
func color(_ hex: Int) -> CGColor {
    CGColor(colorSpace: space, components: [CGFloat(hex >> 16) / 255, CGFloat(hex >> 8 & 255) / 255, CGFloat(hex & 255) / 255, 1])!
}

func draw(_ scale: CGFloat) -> NSBitmapImageRep {
    let c = CGContext(data: nil, width: Int(size.width * scale), height: Int(size.height * scale), bitsPerComponent: 8, bytesPerRow: 0, space: space,
                      bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue)!
    c.scaleBy(x: scale, y: scale)
    c.setFillColor(color(0x71808A))
    c.fill(CGRect(origin: .zero, size: size))

    // An arrow from one to the other, with the black edge of a subtitle. Icons stand at 150 and 450, 170 from the top.
    let y = size.height - 170, arrow = CGMutablePath()
    arrow.addLines(between: [CGPoint(x: 262, y: y + 6), CGPoint(x: 318, y: y + 6), CGPoint(x: 318, y: y + 20), CGPoint(x: 344, y: y),
                             CGPoint(x: 318, y: y - 20), CGPoint(x: 318, y: y - 6), CGPoint(x: 262, y: y - 6)])
    arrow.closeSubpath()
    c.setLineJoin(.miter)
    c.setLineWidth(5)
    c.setStrokeColor(color(0x000000))
    c.addPath(arrow)
    c.strokePath()
    c.addPath(arrow)
    c.setFillColor(color(0xFFE14D))
    c.fillPath()

    NSGraphicsContext.current = NSGraphicsContext(cgContext: c, flipped: false)
    let words = NSAttributedString(string: "Drag Serifu onto Applications", attributes: [
        .font: NSFont.systemFont(ofSize: 17, weight: .semibold), .foregroundColor: NSColor.white])
    words.draw(at: NSPoint(x: (size.width - words.size().width) / 2, y: size.height - 62))
    let rep = NSBitmapImageRep(cgImage: c.makeImage()!)
    rep.size = size
    return rep
}

let both = NSBitmapImageRep.tiffRepresentationOfImageReps(in: [draw(1), draw(2)], using: .lzw, factor: 0)!
try both.write(to: URL(fileURLWithPath: CommandLine.arguments[1]))
