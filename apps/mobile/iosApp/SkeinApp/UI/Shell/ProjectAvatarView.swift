import SwiftUI
#if canImport(UIKit)
import UIKit
#endif

// MARK: - Thread-Safe Project Icon Cache

private final class ProjectIconImageCache: @unchecked Sendable {
    static let shared = ProjectIconImageCache()
    private let cache = NSCache<NSString, UIImage>()

    init() {
        cache.countLimit = 128
    }

    func image(forKey key: String) -> UIImage? {
        cache.object(forKey: key as NSString)
    }

    func insert(_ image: UIImage, forKey key: String) {
        cache.setObject(image, forKey: key as NSString)
    }

    static func decodeBase64Image(_ raw: String) -> UIImage? {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return nil }
        let payload: String
        if let comma = trimmed.firstIndex(of: ","), trimmed[..<comma].contains("base64") {
            payload = String(trimmed[trimmed.index(after: comma)...])
        } else {
            payload = trimmed
        }
        guard let data = Data(base64Encoded: payload, options: .ignoreUnknownCharacters),
              !data.isEmpty else {
            return nil
        }
        return UIImage(data: data)
    }
}

private func projectAvatarHashIndex(_ seed: String) -> Int {
    guard !seed.isEmpty else { return 0 }
    var hash: UInt32 = 0x811c9dc5
    for byte in seed.utf8 {
        hash ^= UInt32(byte)
        hash = hash &* 0x01000193
    }
    return Int(hash % 6)
}

private func projectMonogram(_ name: String) -> String {
    let cleaned = name.trimmingCharacters(in: .whitespacesAndNewlines)
    guard !cleaned.isEmpty else { return "?" }
    let tokens = cleaned
        .split(whereSeparator: { $0 == "-" || $0 == "_" || $0 == " " || $0 == "/" || $0 == "." })
        .filter { !$0.isEmpty }
    if tokens.count >= 2,
       let first = tokens[0].first,
       let second = tokens[1].first,
       first.isASCII && second.isASCII {
        return "\(first)\(second)".uppercased()
    }
    return String(cleaned.prefix(1)).uppercased()
}

// MARK: - Public Project Avatar View

public struct ProjectAvatarView: View {
    @Environment(\.skeinPalette) private var palette

    public let project: Project?
    public let fallbackName: String
    public let size: CGFloat

    @State private var decodedImage: UIImage?
    @State private var loadedKey: String = ""

    public init(project: Project?, fallbackName: String = "", size: CGFloat = 28) {
        self.project = project
        self.fallbackName = fallbackName
        self.size = size
    }

    private var displayName: String {
        let projName = project?.name.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        if !projName.isEmpty { return projName }
        let fb = fallbackName.trimmingCharacters(in: .whitespacesAndNewlines)
        if !fb.isEmpty { return fb }
        return project?.id ?? ""
    }

    private var rawBase64: String {
        project?.iconPngBase64.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
    }

    private var cacheKey: String {
        guard !rawBase64.isEmpty else { return "" }
        let iconHash = project?.iconHash.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        if !iconHash.isEmpty { return "hash:\(iconHash)" }
        return "b64:\(rawBase64.count):\(rawBase64.prefix(32))"
    }

    private var cornerRadius: CGFloat {
        max(5, round(size * 0.24))
    }

    private var monogramAccent: Color {
        switch projectAvatarHashIndex(displayName) {
        case 0: return palette.colleague1
        case 1: return palette.colleague2
        case 2: return palette.colleague3
        case 3: return palette.colleague4
        case 4: return palette.statusInfo
        default: return palette.accent
        }
    }

    public var body: some View {
        let key = cacheKey
        let syncCached = (!key.isEmpty) ? ProjectIconImageCache.shared.image(forKey: key) : nil
        let activeImage = syncCached ?? (loadedKey == key ? decodedImage : nil)

        Group {
            if let img = activeImage {
                Image(uiImage: img)
                    .resizable()
                    .interpolation(.high)
                    .scaledToFill()
                    .frame(width: size, height: size)
                    .clipShape(RoundedRectangle(cornerRadius: cornerRadius, style: .continuous))
                    .overlay(
                        RoundedRectangle(cornerRadius: cornerRadius, style: .continuous)
                            .strokeBorder(palette.borderSubtle, lineWidth: 0.5)
                    )
            } else {
                ZStack {
                    RoundedRectangle(cornerRadius: cornerRadius, style: .continuous)
                        .fill(monogramAccent.opacity(palette.isDark ? 0.22 : 0.14))
                        .overlay(
                            RoundedRectangle(cornerRadius: cornerRadius, style: .continuous)
                                .strokeBorder(monogramAccent.opacity(palette.isDark ? 0.42 : 0.30), lineWidth: 0.75)
                        )
                    Text(projectMonogram(displayName))
                        .font(.skein(size: max(9, round(size * 0.44)), weight: .semibold))
                        .foregroundStyle(monogramAccent)
                        .lineLimit(1)
                        .minimumScaleFactor(0.7)
                }
                .frame(width: size, height: size)
            }
        }
        .accessibilityHidden(true)
        .task(id: key) {
            guard !key.isEmpty else {
                decodedImage = nil
                loadedKey = ""
                return
            }
            if let hit = ProjectIconImageCache.shared.image(forKey: key) {
                decodedImage = hit
                loadedKey = key
                return
            }
            let payload = rawBase64
            let image = await Task.detached(priority: .utility) {
                ProjectIconImageCache.decodeBase64Image(payload)
            }.value
            guard !Task.isCancelled else { return }
            if let image {
                ProjectIconImageCache.shared.insert(image, forKey: key)
            }
            decodedImage = image
            loadedKey = key
        }
    }
}
