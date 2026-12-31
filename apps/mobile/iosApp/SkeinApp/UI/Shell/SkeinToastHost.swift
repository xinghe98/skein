import SwiftUI

// MARK: - Global Toast Host (Max 4 Stacked, 5 Semantic Tones, Swipe-to-Dismiss)

public struct SkeinToastHost: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    public init() {}

    private var visibleToasts: [SkeinToastItem] {
        Array(store.toasts.suffix(SkeinAppStore.maxVisibleToasts))
    }

    public var body: some View {
        if !visibleToasts.isEmpty {
            VStack(spacing: SkeinWidgetTokens.space2) {
                ForEach(visibleToasts) { item in
                    SkeinToastCardView(
                        item: item,
                        onDismiss: {
                            withAnimation(SkeinMotion.fast(reduceMotion: reduceMotion)) {
                                store.dismissToast(id: item.id)
                            }
                        }
                    )
                    .transition(
                        reduceMotion
                            ? .opacity
                            : .asymmetric(
                                insertion: .move(edge: .bottom).combined(with: .opacity),
                                removal: .move(edge: .bottom).combined(with: .opacity)
                            )
                    )
                }
            }
            .padding(.horizontal, SkeinWidgetTokens.space4)
            .frame(maxWidth: 400)
            .animation(SkeinMotion.fast(reduceMotion: reduceMotion), value: visibleToasts.map(\.id))
        }
    }
}

private struct SkeinToastCardView: View {
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    let item: SkeinToastItem
    let onDismiss: () -> Void

    @State private var dragOffsetX: CGFloat = 0
    @State private var isDismissing: Bool = false

    private var toneColor: Color {
        switch item.tone {
        case .neutral: return palette.textMuted
        case .info: return palette.statusInfo
        case .success: return palette.badgeSuccess
        case .warning: return palette.badgeWarning
        case .danger: return palette.badgeDeletion
        }
    }

    private var iconName: String {
        switch item.tone {
        case .neutral, .info: return "info.circle"
        case .success: return "checkmark.circle"
        case .warning, .danger: return "exclamationmark.triangle"
        }
    }

    private var cardBackground: some View {
        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
            .fill(palette.popoverBg)
            .overlay(
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                    .fill(item.tone == .neutral ? Color.clear : toneColor.opacity(palette.isDark ? 0.10 : 0.06))
            )
            .overlay(
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                    .strokeBorder(
                        item.tone == .neutral ? palette.borderSubtle : toneColor.opacity(0.38),
                        lineWidth: SkeinWidgetTokens.borderResting
                    )
            )
    }

    private var swipeOpacity: Double {
        let ratio = min(1.0, abs(Double(dragOffsetX)) / 96.0)
        return max(0.22, 1.0 - ratio * 0.65)
    }

    public var body: some View {
        HStack(alignment: .center, spacing: SkeinWidgetTokens.space3) {
            Image(systemName: iconName)
                .font(.system(size: 16, weight: .semibold))
                .foregroundStyle(toneColor)
                .frame(width: 20, height: 20)

            VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceHair) {
                Text(item.title.resolve(localeTag: locale))
                    .font(.skein(size: 13.5, weight: .medium))
                    .foregroundStyle(palette.text)
                    .fixedSize(horizontal: false, vertical: true)

                if let bodySpec = item.body {
                    Text(bodySpec.resolve(localeTag: locale))
                        .font(.skein(size: 12, weight: .regular))
                        .foregroundStyle(palette.textMuted)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)

            Button(action: onDismiss) {
                Image(systemName: "xmark")
                    .font(.system(size: 12, weight: .semibold))
                    .foregroundStyle(item.tone == .danger ? palette.text : palette.textMuted)
                    .frame(width: 28, height: 28)
                    .background(Circle().fill(palette.surfaceHover.opacity(0.75)))
                    .frame(width: 44, height: 44)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(skeinTr(locale, SkeinStr.common_dismiss))
        }
        .padding(.leading, SkeinWidgetTokens.space4)
        .padding(.trailing, SkeinWidgetTokens.space1)
        .padding(.vertical, SkeinWidgetTokens.spaceTight)
        .background(cardBackground)
        .shadow(color: palette.insetFrameBg.opacity(palette.isDark ? 0.45 : 0.14), radius: 10, x: 0, y: 4)
        .offset(x: dragOffsetX)
        .opacity(swipeOpacity)
        .gesture(
            DragGesture(minimumDistance: 12)
                .onChanged { value in
                    guard !isDismissing else { return }
                    guard abs(value.translation.width) > abs(value.translation.height) else { return }
                    dragOffsetX = value.translation.width
                }
                .onEnded { value in
                    guard !isDismissing else { return }
                    let threshold: CGFloat = 88
                    if abs(value.translation.width) >= threshold || abs(value.predictedEndTranslation.width) >= 180 {
                        isDismissing = true
                        let dir: CGFloat = value.translation.width >= 0 ? 1 : -1
                        if reduceMotion {
                            onDismiss()
                        } else {
                            withAnimation(SkeinMotion.fast(reduceMotion: false)) {
                                dragOffsetX = dir * 280
                            }
                            Task { @MainActor in
                                try? await Task.sleep(nanoseconds: 140_000_000)
                                onDismiss()
                            }
                        }
                    } else {
                        withAnimation(SkeinMotion.fast(reduceMotion: reduceMotion)) {
                            dragOffsetX = 0
                        }
                    }
                }
        )
    }
}
