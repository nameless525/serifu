// Draws the icon: `draw icon.png`. The mark is that of app/icon/draw.swift, with the same numbers. Here
// the plate goes to the edges, since iOS cuts the corners itself, and nothing may be see-through.
import AppKit

let space = CGColorSpace(name: CGColorSpace.sRGB)!
func color(_ hex: Int) -> CGColor {
    CGColor(colorSpace: space, components: [CGFloat(hex >> 16) / 255, CGFloat(hex >> 8 & 255) / 255, CGFloat(hex & 255) / 255, 1])!
}

/// 「 and 」 with arms this thick. The second is the first turned around the middle.
func brackets(thick t: CGFloat, wide w: CGFloat, high h: CGFloat, spanX: CGFloat, spanY: CGFloat) -> CGPath {
    let p = CGMutablePath(), x = 512 - spanX / 2, y = 512 + spanY / 2
    p.addLines(between: [CGPoint(x: x, y: y), CGPoint(x: x + w, y: y), CGPoint(x: x + w, y: y - t), CGPoint(x: x + t, y: y - t),
                         CGPoint(x: x + t, y: y - h), CGPoint(x: x, y: y - h)])
    p.closeSubpath()
    var turn = CGAffineTransform(translationX: 1024, y: 1024).rotated(by: .pi)
    let both = CGMutablePath()
    both.addPath(p)
    both.addPath(p.copy(using: &turn)!)
    return both
}

let c = CGContext(data: nil, width: 1024, height: 1024, bitsPerComponent: 8, bytesPerRow: 0, space: space, bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue)!
let tone = CGGradient(colorsSpace: space, colors: [color(0x25323B), color(0x11171B)] as CFArray, locations: [0, 1])!
c.drawLinearGradient(tone, start: CGPoint(x: 512, y: 1024), end: CGPoint(x: 512, y: 0), options: [])

// As large on its plate as on a Mac: 1024 to 824.
let mark = brackets(thick: 114, wide: 294, high: 410, spanX: 592, spanY: 680)
c.setLineJoin(.miter)
c.setStrokeColor(color(0x000000))
c.setLineWidth(64)
for down in [0, -18] as [CGFloat] { // the black edge of a subtitle, thicker below than above
    c.saveGState()
    c.translateBy(x: 0, y: down)
    c.addPath(mark)
    c.strokePath()
    c.restoreGState()
}
c.addPath(mark)
c.setFillColor(color(0xFFE14D))
c.fillPath()
try NSBitmapImageRep(cgImage: c.makeImage()!).representation(using: .png, properties: [:])!.write(to: URL(fileURLWithPath: CommandLine.arguments[1]))
