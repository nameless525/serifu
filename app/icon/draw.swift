// Draws the icon: `swift draw.swift Serifu.iconset`. iconutil makes the .icns of it.
//
// The mark is the pair of corner brackets that Japanese puts around spoken lines, in the yellow and
// black of a subtitle, on the colour of the page. All numbers are on the 1024 grid that Apple uses:
// a plate of 824 with 100 around it.
import SwiftUI

let folder = CommandLine.arguments[1]
let space = CGColorSpace(name: CGColorSpace.sRGB)!
func color(_ hex: Int, _ alpha: CGFloat = 1) -> CGColor {
    CGColor(colorSpace: space, components: [CGFloat(hex >> 16) / 255, CGFloat(hex >> 8 & 255) / 255, CGFloat(hex & 255) / 255, alpha])!
}

/// The system's own rounded square, whose sides run into the corners without a break.
func plate(_ r: CGRect) -> CGPath {
    RoundedRectangle(cornerRadius: r.width * 0.225, style: .continuous).path(in: r).cgPath
}

/// 「 and 」 with arms this thick. The second is the first turned around the middle.
func brackets(thick t: CGFloat, wide w: CGFloat, high h: CGFloat, spanX: CGFloat, spanY: CGFloat) -> CGPath {
    let p = CGMutablePath(), x = 512 - spanX / 2, y = 512 + spanY / 2 // the outer corner at the top left
    p.addLines(between: [CGPoint(x: x, y: y), CGPoint(x: x + w, y: y), CGPoint(x: x + w, y: y - t), CGPoint(x: x + t, y: y - t),
                         CGPoint(x: x + t, y: y - h), CGPoint(x: x, y: y - h)])
    p.closeSubpath()
    var turn = CGAffineTransform(translationX: 1024, y: 1024).rotated(by: .pi)
    let both = CGMutablePath()
    both.addPath(p)
    both.addPath(p.copy(using: &turn)!)
    return both
}

func draw(_ px: Int) -> CGImage {
    let c = CGContext(data: nil, width: px, height: px, bitsPerComponent: 8, bytesPerRow: 0, space: space, bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)!
    let unit = CGFloat(px) / 1024
    c.scaleBy(x: unit, y: unit)
    c.interpolationQuality = .high

    // Small sizes get a larger plate and a heavier mark. Every edge of the mark is on a whole pixel.
    let small = px <= 32
    let pixel = 1 / unit
    func snap(_ v: CGFloat, to n: CGFloat = 1) -> CGFloat { (v / pixel / n).rounded() * pixel * n }
    let margin: CGFloat = small ? pixel * CGFloat(px / 16) : 100
    let r = CGRect(x: margin, y: margin, width: 1024 - 2 * margin, height: 1024 - 2 * margin)
    let shape = plate(r)

    if !small {
        c.saveGState()
        c.setShadow(offset: CGSize(width: 0, height: -10 * unit), blur: 24 * unit, color: color(0, 0.32))
        c.addPath(shape)
        c.setFillColor(color(0x11171B))
        c.fillPath()
        c.restoreGState()
    }
    c.saveGState()
    c.addPath(shape)
    c.clip()
    // Light from above, as on every icon in the Dock, and no more than that.
    let tone = CGGradient(colorsSpace: space, colors: [color(0x25323B), color(0x11171B)] as CFArray, locations: [0, 1])!
    c.drawLinearGradient(tone, start: CGPoint(x: 512, y: r.maxY), end: CGPoint(x: 512, y: r.minY), options: [])
    if !small {
        c.addPath(shape)
        c.setStrokeColor(color(0xFFFFFF, 0.10))
        c.setLineWidth(6)
        c.strokePath()
    }
    c.restoreGState()

    let (thick, wide, high, spanX, spanY): (CGFloat, CGFloat, CGFloat, CGFloat, CGFloat) = small ? (118, 300, 420, 620, 690) : (92, 236, 330, 476, 548)
    let mark = brackets(thick: snap(thick), wide: snap(wide), high: snap(high), spanX: snap(spanX, to: 2), spanY: snap(spanY, to: 2))
    // The black edge of a subtitle: drawn around the letter, and thicker below than above.
    if px >= 64 {
        c.setLineJoin(.miter)
        c.setStrokeColor(color(0x000000))
        c.setLineWidth(snap(52, to: 2))
        c.addPath(mark)
        c.strokePath()
        c.saveGState()
        c.translateBy(x: 0, y: -snap(14))
        c.addPath(mark)
        c.strokePath()
        c.restoreGState()
    }
    c.addPath(mark)
    c.setFillColor(color(0xFFE14D))
    c.fillPath()
    return c.makeImage()!
}

try FileManager.default.createDirectory(atPath: folder, withIntermediateDirectories: true)
for size in [16, 32, 128, 256, 512] {
    for scale in [1, 2] {
        let name = "icon_\(size)x\(size)\(scale == 2 ? "@2x" : "").png"
        let rep = NSBitmapImageRep(cgImage: draw(size * scale))
        rep.size = NSSize(width: size, height: size)
        try rep.representation(using: .png, properties: [:])!.write(to: URL(fileURLWithPath: folder).appendingPathComponent(name))
    }
}
