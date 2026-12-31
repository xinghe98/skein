import Foundation
import SwiftUI
import UIKit

// MARK: - Image Attachment Helpers

private let imageFileExtensions: Set<String> = [
    "png", "jpg", "jpeg", "gif", "webp", "heic", "heif", "bmp", "tiff", "tif", "svg"
]

public func isImageContextAttachment(_ attachment: ContextAttachment) -> Bool {
    let trimmedPath = attachment.path.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    let ext = (trimmedPath as NSString).pathExtension
    if imageFileExtensions.contains(ext) { return true }
    let trimmedContent = attachment.content.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    return trimmedContent.hasPrefix("data:image/")
}

public func partitionUserBubbleAttachments(_ attachments: [ContextAttachment]) -> (images: [ContextAttachment], files: [ContextAttachment]) {
    var images: [ContextAttachment] = []
    var files: [ContextAttachment] = []
    for att in attachments {
        if isImageContextAttachment(att) {
            images.append(att)
        } else {
            files.append(att)
        }
    }
    return (images, files)
}

// MARK: - UserBubbleImageStrip

@MainActor
public struct UserBubbleImageStrip: View {
    public let imageAttachments: [ContextAttachment]
    public let hostId: String
    public let projectId: String
    public let worktreeId: String

    private struct ZoomRequest: Identifiable {
        let id = UUID()
        let attachment: ContextAttachment
        let title: String
        var image: UIImage
    }

    private nonisolated static let zoomMaxPixelSize: CGFloat = 2048

    @EnvironmentObject private var store: SkeinAppStore
    @State private var zoomed: ZoomRequest?

    public init(
        imageAttachments: [ContextAttachment],
        hostId: String,
        projectId: String,
        worktreeId: String
    ) {
        self.imageAttachments = imageAttachments
        self.hostId = hostId
        self.projectId = projectId
        self.worktreeId = worktreeId
    }

    public var body: some View {
        if !imageAttachments.isEmpty {
            Group {
                if imageAttachments.count == 1 {
                    UserBubbleImageTile(
                        attachment: imageAttachments[0],
                        isSingle: true,
                        hostId: hostId,
                        projectId: projectId,
                        worktreeId: worktreeId,
                        onZoom: { att, img, title in openZoom(attachment: att, preview: img, title: title) }
                    )
                } else {
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: SkeinWidgetTokens.spaceTight) {
                            ForEach(Array(imageAttachments.enumerated()), id: \.offset) { _, att in
                                UserBubbleImageTile(
                                    attachment: att,
                                    isSingle: false,
                                    hostId: hostId,
                                    projectId: projectId,
                                    worktreeId: worktreeId,
                                    onZoom: { att, img, title in openZoom(attachment: att, preview: img, title: title) }
                                )
                            }
                        }
                    }
                }
            }
            .sheet(item: $zoomed) { target in
                MarkdownImageZoomSheet(image: target.image, title: target.title)
                    .presentationDetents([.large])
            }
        }
    }

    private func openZoom(attachment: ContextAttachment, preview: UIImage, title: String) {
        let req = ZoomRequest(attachment: attachment, title: title, image: preview)
        let reqId = req.id
        zoomed = req

        Task {
            let trimmedContent = attachment.content.trimmingCharacters(in: .whitespacesAndNewlines)
            let highRes: UIImage?
            if !trimmedContent.isEmpty {
                highRes = await Task.detached(priority: .userInitiated) {
                    WorkspaceImageLoader.decodeInlineBase64Image(trimmedContent, maxPixelSize: Self.zoomMaxPixelSize)
                }.value
            } else if !attachment.path.isEmpty {
                highRes = await WorkspaceImageLoader.shared.loadImage(
                    client: store.client,
                    hostId: hostId,
                    projectId: projectId,
                    worktreeId: worktreeId,
                    path: attachment.path,
                    maxPixelSize: Self.zoomMaxPixelSize
                )
            } else {
                highRes = nil
            }
            if let highRes, var active = zoomed, active.id == reqId {
                active.image = highRes
                zoomed = active
            }
        }
    }
}

@MainActor
private struct UserBubbleImageTile: View {
    let attachment: ContextAttachment
    let isSingle: Bool
    let hostId: String
    let projectId: String
    let worktreeId: String
    let onZoom: (ContextAttachment, UIImage, String) -> Void

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @State private var image: UIImage?
    @State private var loadFailed = false

    private var thumbnailMaxPixelSize: CGFloat {
        isSingle ? 512 : 256
    }

    private var displayName: String {
        let raw = attachment.path.trimmingCharacters(in: .whitespacesAndNewlines)
        let base = (raw as NSString).lastPathComponent
        return base.isEmpty ? skeinTr(locale, SkeinStr.image_preview_title) : base
    }

    var body: some View {
        Group {
            if let img = image {
                Button {
                    onZoom(attachment, img, displayName)
                } label: {
                    Image(uiImage: img)
                        .resizable()
                        .scaledToFill()
                        .frame(width: isSingle ? 220 : 96, height: isSingle ? 156 : 84)
                        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        .overlay(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                                .strokeBorder(palette.borderSubtle, lineWidth: 1)
                        )
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(displayName)
            } else if loadFailed {
                HStack(spacing: SkeinWidgetTokens.space1) {
                    Image(systemName: "photo")
                        .font(.system(size: 12))
                        .foregroundStyle(palette.textMuted)
                    Text(displayName)
                        .font(.skein(size: 11))
                        .foregroundStyle(palette.textMuted)
                        .lineLimit(1)
                }
                .padding(.horizontal, SkeinWidgetTokens.space2)
                .padding(.vertical, SkeinWidgetTokens.spaceTight)
                .background(palette.surfaceInset)
                .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                .overlay(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD)
                        .strokeBorder(palette.borderSubtle, lineWidth: 1)
                )
            } else {
                ZStack {
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                        .fill(palette.surfaceInset)
                    ProgressView()
                        .scaleEffect(0.75)
                        .tint(palette.textMuted)
                }
                .frame(width: isSingle ? 160 : 88, height: isSingle ? 100 : 80)
                .overlay(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                        .strokeBorder(palette.borderSubtle, lineWidth: 1)
                )
            }
        }
        .task(id: "\(hostId)|\(projectId)|\(worktreeId)|\(isSingle)|\(attachment.path)|\(attachment.content.prefix(32))") {
            let maxPx = thumbnailMaxPixelSize
            let trimmedContent = attachment.content.trimmingCharacters(in: .whitespacesAndNewlines)
            if !trimmedContent.isEmpty {
                let decoded = await Task.detached(priority: .userInitiated) {
                    WorkspaceImageLoader.decodeInlineBase64Image(trimmedContent, maxPixelSize: maxPx)
                }.value
                if let decoded {
                    image = decoded
                    return
                }
            }
            if !attachment.path.isEmpty,
               let loaded = await WorkspaceImageLoader.shared.loadImage(
                   client: store.client,
                   hostId: hostId,
                   projectId: projectId,
                   worktreeId: worktreeId,
                   path: attachment.path,
                   maxPixelSize: maxPx
               ) {
                image = loaded
                return
            }
            loadFailed = true
        }
    }
}
