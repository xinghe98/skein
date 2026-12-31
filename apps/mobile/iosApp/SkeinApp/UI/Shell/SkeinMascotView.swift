import SwiftUI
#if canImport(UIKit)
import UIKit
#endif

// MARK: - Sprite Frame Cache

private final class MascotSpriteCache: @unchecked Sendable {
    static let shared = MascotSpriteCache()
    static let frameCount = 4

    private let cache = NSCache<NSString, NSArray>()

    func frames(named assetName: String) -> [UIImage]? {
        let key = assetName as NSString
        if let cached = cache.object(forKey: key) as? [UIImage] {
            return cached
        }
        guard let image = UIImage(named: assetName), let cg = image.cgImage else {
            return nil
        }
        let width = cg.width
        let height = cg.height
        // Only slice horizontal 4-frame sprite strips (e.g. 512x128).
        guard width >= height * 2, height > 0 else {
            return nil
        }
        let frameWidth = width / Self.frameCount
        var sliced: [UIImage] = []
        sliced.reserveCapacity(Self.frameCount)
        for idx in 0..<Self.frameCount {
            let rect = CGRect(x: idx * frameWidth, y: 0, width: frameWidth, height: height)
            if let cropped = cg.cropping(to: rect) {
                sliced.append(UIImage(cgImage: cropped, scale: image.scale, orientation: image.imageOrientation))
            }
        }
        guard sliced.count == Self.frameCount else { return nil }
        cache.setObject(sliced as NSArray, forKey: key)
        return sliced
    }
}

private func fnv1aPhaseOffset(_ sessionId: String) -> Int {
    guard !sessionId.isEmpty else { return 0 }
    var hash: UInt32 = 0x811c9dc5
    for byte in sessionId.utf8 {
        hash ^= UInt32(byte)
        hash = hash &* 0x01000193
    }
    return Int(hash % UInt32(MascotSpriteCache.frameCount))
}

// MARK: - Public Mascot View

public struct SkeinMascotView: View {
    public enum Pose: String, Sendable {
        case welcome = "mascot_welcome"
        case empty = "mascot_empty"
        case sidebarWorking = "mascot_sidebar_working"
        case sidebarNeedsInput = "mascot_sidebar_needs_input"
    }

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    public let pose: Pose
    public let size: CGFloat
    private let phaseSeed: String

    public init(pose: Pose, size: CGFloat = 64) {
        self.pose = pose
        self.size = size
        self.phaseSeed = ""
    }

    fileprivate init(pose: Pose, size: CGFloat, phaseSeed: String) {
        self.pose = pose
        self.size = size
        self.phaseSeed = phaseSeed
    }

    private var isSpritePose: Bool {
        pose == .sidebarWorking || pose == .sidebarNeedsInput
    }

    private var frameDuration: TimeInterval {
        pose == .sidebarWorking ? 0.14 : 0.19
    }

    public var body: some View {
        if isSpritePose, let frames = MascotSpriteCache.shared.frames(named: pose.rawValue) {
            if reduceMotion {
                Image(uiImage: frames[0])
                    .resizable()
                    .interpolation(.low)
                    .scaledToFit()
                    .frame(width: size, height: size)
                    .accessibilityHidden(true)
            } else {
                TimelineView(.periodic(from: .now, by: frameDuration)) { context in
                    let elapsed = context.date.timeIntervalSinceReferenceDate
                    let phase = fnv1aPhaseOffset(phaseSeed)
                    let step = Int((elapsed / frameDuration).rounded(.down))
                    let idx = ((step + phase) % MascotSpriteCache.frameCount + MascotSpriteCache.frameCount) % MascotSpriteCache.frameCount
                    let bobAmplitude: CGFloat = pose == .sidebarWorking ? 0.55 : 0.75
                    let bobPeriod: TimeInterval = pose == .sidebarWorking ? 0.28 : 0.76
                    let bobY = bobAmplitude * CGFloat(sin((elapsed / bobPeriod) * 2.0 * .pi + Double(phase) * .pi * 0.5))

                    Image(uiImage: frames[idx])
                        .resizable()
                        .interpolation(.low)
                        .scaledToFit()
                        .frame(width: size, height: size)
                        .offset(y: bobY)
                        .accessibilityHidden(true)
                }
            }
        } else {
            Image(pose.rawValue)
                .resizable()
                .scaledToFit()
                .frame(height: size)
                .accessibilityHidden(true)
        }
    }
}

// MARK: - Sidebar Mascot with Overlapped Harness Logo Chip(s)

struct SidebarMascotWithHarnessOverlap: View {
    @Environment(\.skeinPalette) private var palette

    let pose: SkeinMascotView.Pose
    let sessionId: String
    let harnesses: [String]
    let cutoutRingColor: Color
    var compact: Bool = false

    private var mascotSize: CGFloat { compact ? 20 : 24 }
    private var chipSize: CGFloat { compact ? 13 : 15 }
    private var logoSize: CGFloat { compact ? 8.5 : 10 }
    private var firstLeft: CGFloat { compact ? 12 : 15 }
    private var topOffset: CGFloat { compact ? 7 : 9 }
    private var stride: CGFloat { compact ? 8 : 9 }

    private var visibleHarnesses: [String] {
        Array(harnesses.prefix(3))
    }

    private var compositeWidth: CGFloat {
        let count = visibleHarnesses.count
        guard count > 0 else { return mascotSize }
        return firstLeft + chipSize + stride * CGFloat(count - 1)
    }

    var body: some View {
        ZStack(alignment: .topLeading) {
            SkeinMascotView(pose: pose, size: mascotSize, phaseSeed: sessionId)

            ForEach(Array(visibleHarnesses.enumerated().reversed()), id: \.offset) { index, harness in
                ZStack {
                    Circle()
                        .fill(index == 0 ? palette.surface : palette.surfaceInset)
                        .overlay(
                            Circle()
                                .strokeBorder(cutoutRingColor, lineWidth: 1)
                        )
                    BrandLogoView(brandId: resolveHarnessBrandId(harness), size: logoSize)
                }
                .frame(width: chipSize, height: chipSize)
                .offset(x: firstLeft + stride * CGFloat(index), y: topOffset)
            }
        }
        .frame(width: compositeWidth, height: mascotSize, alignment: .topLeading)
        .accessibilityHidden(true)
    }
}
