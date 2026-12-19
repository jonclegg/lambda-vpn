import CoreGraphics
import Foundation
import ImageIO
import UniformTypeIdentifiers

let directory = URL(fileURLWithPath: CommandLine.arguments[1])
let colors = CGColorSpace(name: CGColorSpace.sRGB)!

func drawIcon(size: Int, filename: String) {
    let context = CGContext(data: nil, width: size, height: size, bitsPerComponent: 8,
                            bytesPerRow: 0, space: colors,
                            bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)!
    let scale = CGFloat(size) / 1024
    context.scaleBy(x: scale, y: scale)
    let tile = CGPath(roundedRect: CGRect(x: 100, y: 100, width: 824, height: 824),
                      cornerWidth: 188, cornerHeight: 188, transform: nil)
    context.saveGState()
    context.setShadow(offset: CGSize(width: 0, height: -12 * scale), blur: 24 * scale,
                      color: CGColor(gray: 0, alpha: 0.27))
    context.addPath(tile)
    context.setFillColor(CGColor(red: 0.06, green: 0.27, blue: 0.78, alpha: 1))
    context.fillPath()
    context.restoreGState()

    context.addPath(tile)
    context.clip()
    let gradient = CGGradient(colorSpace: colors, colorComponents: [
        0.15, 0.80, 1.00, 1,
        0.04, 0.43, 0.98, 1,
        0.12, 0.16, 0.73, 1
    ], locations: [0, 0.5, 1], count: 3)!
    context.drawLinearGradient(gradient, start: CGPoint(x: 220, y: 924),
                               end: CGPoint(x: 770, y: 100),
                               options: [.drawsBeforeStartLocation, .drawsAfterEndLocation])
    context.addPath(tile)
    context.setStrokeColor(CGColor(gray: 1, alpha: 0.27))
    context.setLineWidth(8)
    context.strokePath()

    let shield = CGMutablePath()
    shield.move(to: CGPoint(x: 493, y: 790))
    shield.addQuadCurve(to: CGPoint(x: 531, y: 790), control: CGPoint(x: 512, y: 798))
    shield.addLine(to: CGPoint(x: 733, y: 709))
    shield.addQuadCurve(to: CGPoint(x: 756, y: 675), control: CGPoint(x: 756, y: 700))
    shield.addLine(to: CGPoint(x: 756, y: 532))
    shield.addCurve(to: CGPoint(x: 531, y: 247), control1: CGPoint(x: 756, y: 403),
                    control2: CGPoint(x: 667, y: 304))
    shield.addQuadCurve(to: CGPoint(x: 493, y: 247), control: CGPoint(x: 512, y: 239))
    shield.addCurve(to: CGPoint(x: 268, y: 532), control1: CGPoint(x: 357, y: 304),
                    control2: CGPoint(x: 268, y: 403))
    shield.addLine(to: CGPoint(x: 268, y: 675))
    shield.addQuadCurve(to: CGPoint(x: 291, y: 709), control: CGPoint(x: 268, y: 700))
    shield.closeSubpath()
    context.setShadow(offset: CGSize(width: 0, height: -8 * scale), blur: 16 * scale,
                      color: CGColor(red: 0, green: 0.08, blue: 0.4, alpha: 0.25))
    context.addPath(shield)
    context.setFillColor(CGColor(gray: 1, alpha: 1))
    context.fillPath()
    context.setShadow(offset: .zero, blur: 0, color: nil)

    let lambda = CGMutablePath()
    lambda.move(to: CGPoint(x: 438, y: 650))
    lambda.addCurve(to: CGPoint(x: 507, y: 593), control1: CGPoint(x: 480, y: 650),
                    control2: CGPoint(x: 488, y: 635))
    lambda.addLine(to: CGPoint(x: 572, y: 441))
    lambda.addQuadCurve(to: CGPoint(x: 621, y: 405), control: CGPoint(x: 587, y: 405))
    lambda.move(to: CGPoint(x: 511, y: 577))
    lambda.addLine(to: CGPoint(x: 411, y: 403))
    context.addPath(lambda)
    context.setLineWidth(size <= 32 ? 74 : 64)
    context.setLineCap(.round)
    context.replacePathWithStrokedPath()
    context.clip()
    context.drawLinearGradient(gradient, start: CGPoint(x: 350, y: 850),
                               end: CGPoint(x: 650, y: 280), options: [])

    let file = directory.appendingPathComponent(filename)
    let output = CGImageDestinationCreateWithURL(file as CFURL, UTType.png.identifier as CFString, 1, nil)!
    CGImageDestinationAddImage(output, context.makeImage()!, nil)
    precondition(CGImageDestinationFinalize(output))
}

for points in [16, 32, 128, 256, 512] {
    let name = "icon_\(points)x\(points)"
    drawIcon(size: points, filename: name + ".png")
    drawIcon(size: points * 2, filename: name + "@2x.png")
}
