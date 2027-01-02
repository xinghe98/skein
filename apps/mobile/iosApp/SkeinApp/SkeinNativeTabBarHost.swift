import Foundation
#if canImport(UIKit)
import UIKit
#endif
#if canImport(SkeinShared)
import SkeinShared
#endif

// MARK: - Immutable Cross-Boundary State Snapshot

struct NativeTabBarSnapshot: Sendable, Equatable {
    let visible: Bool
    let selectedIndex: Int
    let sessionsTitle: String
    let hostsTitle: String
    let usageTitle: String
    let settingsTitle: String
    let sessionsBadgeCount: Int
    let isDark: Bool
    let focusedInkArgb: Int64
    let badgeColorArgb: Int64
    let reducedMotion: Bool
}

@MainActor
protocol SkeinNativeTabBarHostTarget: AnyObject {
    func applyNativeTabBarSnapshot(_ snapshot: NativeTabBarSnapshot)
}

// MARK: - KMP <-> Swift Native Liquid Glass Tab Bar Driver

final class SwiftNativeTabBarDriver: NSObject, IosNativeTabBarDriver, @unchecked Sendable {
    private let lock = NSLock()
    private var latestSnapshot: NativeTabBarSnapshot?
    private var actionSink: IosNativeTabBarActionSink?
    private var latestMeasuredFootprintDp: Float?

    @MainActor
    private weak var hostTarget: (any SkeinNativeTabBarHostTarget)?

    var isSupported: Bool {
        #if canImport(UIKit)
        if #available(iOS 26.0, *) {
            return true
        }
        #endif
        return false
    }

    func setActionSink(sink: IosNativeTabBarActionSink?) {
        let cachedFootprint: Float?
        lock.lock()
        actionSink = sink
        cachedFootprint = latestMeasuredFootprintDp
        lock.unlock()

        if let sink, let cachedFootprint {
            sink.onFootprintChanged(footprintAboveSafeAreaDp: cachedFootprint)
        }
    }

    func syncState(
        visible: Bool,
        selectedIndex: Int32,
        sessionsTitle: String,
        hostsTitle: String,
        usageTitle: String,
        settingsTitle: String,
        sessionsBadgeCount: Int32,
        isDark: Bool,
        focusedInkArgb: Int64,
        badgeColorArgb: Int64,
        reducedMotion: Bool
    ) {
        let snapshot = NativeTabBarSnapshot(
            visible: visible,
            selectedIndex: Int(selectedIndex),
            sessionsTitle: sessionsTitle,
            hostsTitle: hostsTitle,
            usageTitle: usageTitle,
            settingsTitle: settingsTitle,
            sessionsBadgeCount: Int(sessionsBadgeCount),
            isDark: isDark,
            focusedInkArgb: focusedInkArgb,
            badgeColorArgb: badgeColorArgb,
            reducedMotion: reducedMotion
        )
        lock.lock()
        latestSnapshot = snapshot
        lock.unlock()

        if Thread.isMainThread {
            MainActor.assumeIsolated {
                self.flushLatestSnapshotOnMainActor()
            }
        } else {
            Task { @MainActor [weak self] in
                self?.flushLatestSnapshotOnMainActor()
            }
        }
    }

    @MainActor
    func attachHost(_ target: any SkeinNativeTabBarHostTarget) {
        hostTarget = target
        flushLatestSnapshotOnMainActor()
    }

    func notifySelectTab(_ index: Int32) {
        lock.lock()
        let sink = actionSink
        lock.unlock()
        sink?.onSelectTab(index: index)
    }

    func notifyFootprintChanged(_ footprintDp: Float) {
        lock.lock()
        latestMeasuredFootprintDp = footprintDp
        let sink = actionSink
        lock.unlock()
        sink?.onFootprintChanged(footprintAboveSafeAreaDp: footprintDp)
    }

    @MainActor
    private func flushLatestSnapshotOnMainActor() {
        lock.lock()
        let snapshot = latestSnapshot
        lock.unlock()
        guard let snapshot, let hostTarget else { return }
        hostTarget.applyNativeTabBarSnapshot(snapshot)
    }
}

// MARK: - iOS 26 Native Liquid Glass UITabBarController Overlay Host

#if canImport(UIKit)
@available(iOS 26.0, *)
private final class PassThroughTabPlaceholderView: UIView {
    override func hitTest(_ point: CGPoint, with event: UIEvent?) -> UIView? {
        nil
    }
}

@available(iOS 26.0, *)
private final class PassThroughTabPlaceholderViewController: UIViewController {
    override func loadView() {
        let placeholder = PassThroughTabPlaceholderView()
        placeholder.backgroundColor = .clear
        placeholder.isOpaque = false
        view = placeholder
    }
}

/// Transparent full-screen overlay hosting UIKit's `UITabBarController`. Only touches that land
/// inside the native iOS 26 Liquid Glass tab bar chrome are claimed; every touch outside the tab
/// bar falls straight through to the underlying Compose Multiplatform `UIViewController`.
@available(iOS 26.0, *)
private final class TabBarPassThroughOverlayView: UIView {
    weak var tabBarController: UITabBarController?
    var isTabBarInteractive: Bool = false

    override func hitTest(_ point: CGPoint, with event: UIEvent?) -> UIView? {
        guard isTabBarInteractive,
              let tbc = tabBarController,
              !tbc.isTabBarHidden,
              !tbc.tabBar.isHidden,
              tbc.tabBar.alpha > 0.01 else {
            return nil
        }
        let tabBarFrame = tbc.tabBar.convert(tbc.tabBar.bounds, to: self)
        if tabBarFrame.isEmpty || point.y < tabBarFrame.minY - 12 {
            return nil
        }
        guard let hit = super.hitTest(point, with: event) else {
            return nil
        }
        if hit === self || hit === tbc.view {
            return nil
        }
        // Identify the placeholder tab content view and its wrapper ancestors (e.g. UITransitionView)
        // dynamically without relying on private UIKit class names, letting all content-area touches
        // pass straight through to the sibling Compose view underneath.
        if let selectedView = tbc.selectedViewController?.view {
            if hit === selectedView || hit.isDescendant(of: selectedView) {
                return nil
            }
            var cursor = selectedView.superview
            while let ancestor = cursor, ancestor !== tbc.view {
                if hit === ancestor {
                    return nil
                }
                cursor = ancestor.superview
            }
        }
        return hit
    }
}

/// Root container for iOS 26+ layering a real system `UITabBarController` (giving 100% native
/// Liquid Glass refraction, floating pill geometry, SF Symbol bounce, and draggable selection lens)
/// cleanly over the single persistent Compose Multiplatform `SkeinRootViewController`.
///
/// Compose Multiplatform `Dialog`, `AlertDialog`, `ModalBottomSheet`, and `DropdownMenu` present
/// inside Compose's higher-level `LayersWindow` (`UIWindow`), so modals automatically appear above
/// the Liquid Glass tab bar without z-order conflicts.
@available(iOS 26.0, *)
final class SkeinLiquidTabRootViewController: UIViewController, UITabBarControllerDelegate, SkeinNativeTabBarHostTarget {
    private let composeViewController: UIViewController
    private let tabBarDriver: SwiftNativeTabBarDriver
    private let hostedTabBarController = UITabBarController()
    private let tabBarOverlayView = TabBarPassThroughOverlayView()
    private let tabPlaceholderControllers: [PassThroughTabPlaceholderViewController]

    private var isSyncingFromKotlin: Bool = false
    private var hasAppliedInitialSnapshot: Bool = false
    private var lastAppliedSnapshot: NativeTabBarSnapshot?
    private var lastReportedFootprint: CGFloat = 0

    init(
        composeViewController: UIViewController,
        tabBarDriver: SwiftNativeTabBarDriver
    ) {
        self.composeViewController = composeViewController
        self.tabBarDriver = tabBarDriver

        let semiboldConfig = UIImage.SymbolConfiguration(weight: .semibold)
        let tabSpecs: [(normal: String, selected: String, useSemiboldSelected: Bool)] = [
            ("text.bubble", "text.bubble.fill", false),
            ("server.rack", "server.rack", true),
            ("chart.bar", "chart.bar.fill", false),
            ("slider.horizontal.3", "slider.horizontal.3", true),
        ]
        self.tabPlaceholderControllers = tabSpecs.enumerated().map { idx, spec in
            let vc = PassThroughTabPlaceholderViewController()
            let normalImage = UIImage(systemName: spec.normal)
            let selectedImage = spec.useSemiboldSelected
                ? UIImage(systemName: spec.selected, withConfiguration: semiboldConfig)
                : UIImage(systemName: spec.selected)
            let item = UITabBarItem(title: "", image: normalImage, selectedImage: selectedImage)
            item.tag = idx
            vc.tabBarItem = item
            return vc
        }

        super.init(nibName: nil, bundle: nil)
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = .clear

        // 1. Mount single persistent Compose root view controller edge-to-edge at index 0.
        addChild(composeViewController)
        composeViewController.view.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(composeViewController.view)
        NSLayoutConstraint.activate([
            composeViewController.view.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            composeViewController.view.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            composeViewController.view.topAnchor.constraint(equalTo: view.topAnchor),
            composeViewController.view.bottomAnchor.constraint(equalTo: view.bottomAnchor),
        ])
        composeViewController.didMove(toParent: self)

        // 2. Configure real UITabBarController for authentic iOS 26 Liquid Glass tab chrome.
        hostedTabBarController.mode = .tabBar
        hostedTabBarController.tabBarMinimizeBehavior = .never
        hostedTabBarController.delegate = self
        hostedTabBarController.viewControllers = tabPlaceholderControllers
        hostedTabBarController.view.backgroundColor = .clear
        hostedTabBarController.view.isOpaque = false
        hostedTabBarController.setTabBarHidden(true, animated: false)

        // 3. Mount transparent pass-through overlay above Compose so Liquid Glass refracts
        //    Compose's live Metal pixels while letting all non-tab-bar touches pass through.
        tabBarOverlayView.backgroundColor = .clear
        tabBarOverlayView.isOpaque = false
        tabBarOverlayView.translatesAutoresizingMaskIntoConstraints = false
        tabBarOverlayView.tabBarController = hostedTabBarController
        tabBarOverlayView.isTabBarInteractive = false
        view.addSubview(tabBarOverlayView)
        NSLayoutConstraint.activate([
            tabBarOverlayView.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            tabBarOverlayView.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            tabBarOverlayView.topAnchor.constraint(equalTo: view.topAnchor),
            tabBarOverlayView.bottomAnchor.constraint(equalTo: view.bottomAnchor),
        ])

        addChild(hostedTabBarController)
        hostedTabBarController.view.translatesAutoresizingMaskIntoConstraints = false
        tabBarOverlayView.addSubview(hostedTabBarController.view)
        NSLayoutConstraint.activate([
            hostedTabBarController.view.leadingAnchor.constraint(equalTo: tabBarOverlayView.leadingAnchor),
            hostedTabBarController.view.trailingAnchor.constraint(equalTo: tabBarOverlayView.trailingAnchor),
            hostedTabBarController.view.topAnchor.constraint(equalTo: tabBarOverlayView.topAnchor),
            hostedTabBarController.view.bottomAnchor.constraint(equalTo: tabBarOverlayView.bottomAnchor),
        ])
        hostedTabBarController.didMove(toParent: self)

        tabBarDriver.attachHost(self)
    }

    override func viewDidAppear(_ animated: Bool) {
        super.viewDidAppear(animated)
        ensureTransparentTransitionAncestors()
        reportTabBarFootprintIfNeeded()
    }

    override func viewDidLayoutSubviews() {
        super.viewDidLayoutSubviews()
        ensureTransparentTransitionAncestors()
        reportTabBarFootprintIfNeeded()
    }

    override func viewSafeAreaInsetsDidChange() {
        super.viewSafeAreaInsetsDidChange()
        reportTabBarFootprintIfNeeded()
    }

    override var childForStatusBarStyle: UIViewController? {
        composeViewController
    }

    override var childForStatusBarHidden: UIViewController? {
        composeViewController
    }

    override var childForHomeIndicatorAutoHidden: UIViewController? {
        composeViewController
    }

    override var childForScreenEdgesDeferringSystemGestures: UIViewController? {
        composeViewController
    }

    // MARK: - SkeinNativeTabBarHostTarget

    func applyNativeTabBarSnapshot(_ snapshot: NativeTabBarSnapshot) {
        let previous = lastAppliedSnapshot
        lastAppliedSnapshot = snapshot

        isSyncingFromKotlin = true
        defer { isSyncingFromKotlin = false }

        // Synchronize user interface style so Liquid Glass switches seamlessly between light/dark themes.
        if previous?.isDark != snapshot.isDark {
            let uiStyle: UIUserInterfaceStyle = snapshot.isDark ? .dark : .light
            overrideUserInterfaceStyle = uiStyle
            hostedTabBarController.overrideUserInterfaceStyle = uiStyle
        }

        // Apply active ink tint from Skein's calibrated theme tokens without overriding
        // UITabBarAppearance so Apple's native iOS 26 Liquid Glass material stays 100% intact.
        if previous?.focusedInkArgb != snapshot.focusedInkArgb {
            hostedTabBarController.tabBar.tintColor = Self.uiColor(argb: snapshot.focusedInkArgb)
        }

        // Update localized tab titles from Compose single-source i18n catalog.
        let titles = [
            snapshot.sessionsTitle,
            snapshot.hostsTitle,
            snapshot.usageTitle,
            snapshot.settingsTitle,
        ]
        for (idx, title) in titles.enumerated() where idx < tabPlaceholderControllers.count {
            let item = tabPlaceholderControllers[idx].tabBarItem
            if item?.title != title {
                item?.title = title
            }
        }

        // Update Sessions approvals badge + semantic statusApproval color.
        if let sessionsItem = tabPlaceholderControllers.first?.tabBarItem {
            let badgeText: String? = snapshot.sessionsBadgeCount > 0
                ? (snapshot.sessionsBadgeCount > 99 ? "99+" : "\(snapshot.sessionsBadgeCount)")
                : nil
            if sessionsItem.badgeValue != badgeText {
                sessionsItem.badgeValue = badgeText
            }
            if previous?.badgeColorArgb != snapshot.badgeColorArgb {
                sessionsItem.badgeColor = Self.uiColor(argb: snapshot.badgeColorArgb)
            }
        }

        // Synchronize active tab selection.
        let clampedIndex = max(0, min(tabPlaceholderControllers.count - 1, snapshot.selectedIndex))
        if hostedTabBarController.selectedIndex != clampedIndex {
            hostedTabBarController.selectedIndex = clampedIndex
        }

        // Synchronize visibility (disable hit-testing immediately when hiding so detail composers
        // at the bottom of the screen never lose touches during the hide animation).
        tabBarOverlayView.isTabBarInteractive = snapshot.visible
        let shouldHide = !snapshot.visible
        if !hasAppliedInitialSnapshot {
            hasAppliedInitialSnapshot = true
            hostedTabBarController.setTabBarHidden(shouldHide, animated: false)
        } else if previous?.visible != snapshot.visible {
            hostedTabBarController.setTabBarHidden(shouldHide, animated: !snapshot.reducedMotion)
        }

        ensureTransparentTransitionAncestors()
        if snapshot.visible {
            view.setNeedsLayout()
            reportTabBarFootprintIfNeeded()
        }
    }

    // MARK: - UITabBarControllerDelegate

    func tabBarController(_ tabBarController: UITabBarController, didSelect viewController: UIViewController) {
        ensureTransparentTransitionAncestors()
        guard !isSyncingFromKotlin else { return }
        guard let idx = tabBarController.viewControllers?.firstIndex(of: viewController) else { return }
        tabBarDriver.notifySelectTab(Int32(idx))
    }

    // MARK: - Helpers

    private func ensureTransparentTransitionAncestors() {
        hostedTabBarController.view.backgroundColor = .clear
        hostedTabBarController.view.isOpaque = false
        guard let selectedView = hostedTabBarController.selectedViewController?.view else { return }
        selectedView.backgroundColor = .clear
        selectedView.isOpaque = false
        var cursor = selectedView.superview
        while let ancestor = cursor, ancestor !== hostedTabBarController.view {
            if ancestor.backgroundColor != .clear {
                ancestor.backgroundColor = .clear
            }
            if ancestor.isOpaque {
                ancestor.isOpaque = false
            }
            cursor = ancestor.superview
        }
    }

    private func reportTabBarFootprintIfNeeded() {
        guard lastAppliedSnapshot?.visible == true, !hostedTabBarController.isTabBarHidden else {
            return
        }
        let boundsMaxY = view.bounds.maxY
        guard boundsMaxY > 0 else { return }

        let safeBottom = view.safeAreaInsets.bottom
        let guideMaxY = hostedTabBarController.contentLayoutGuide.layoutFrame.maxY
        let guideClearance = (guideMaxY > 0 && guideMaxY < boundsMaxY) ? (boundsMaxY - guideMaxY) : 0

        let tabBarFrame = hostedTabBarController.tabBar.convert(hostedTabBarController.tabBar.bounds, to: view)
        let frameClearance = (tabBarFrame.height > 20 && tabBarFrame.minY > 0 && tabBarFrame.minY < boundsMaxY)
            ? (boundsMaxY - tabBarFrame.minY)
            : 0

        let totalBottomClearance: CGFloat
        if guideClearance >= 44 && guideClearance <= 160 {
            totalBottomClearance = guideClearance
        } else if frameClearance >= 44 && frameClearance <= 160 {
            totalBottomClearance = frameClearance
        } else {
            return
        }

        // Compose adds WindowInsets.navigationBars (== safeBottom) independently, so report
        // the extra footprint above safeBottom (matching SkeinBottomNavBarFootprint).
        let aboveSafeArea = max(48, min(110, totalBottomClearance - safeBottom))
        let rounded = (aboveSafeArea * 2).rounded() / 2
        if abs(rounded - lastReportedFootprint) >= 0.5 {
            lastReportedFootprint = rounded
            tabBarDriver.notifyFootprintChanged(Float(rounded))
        }
    }

    private static func uiColor(argb: Int64) -> UIColor {
        let value = UInt64(bitPattern: argb)
        let alpha = CGFloat((value >> 24) & 0xFF) / 255.0
        let red = CGFloat((value >> 16) & 0xFF) / 255.0
        let green = CGFloat((value >> 8) & 0xFF) / 255.0
        let blue = CGFloat(value & 0xFF) / 255.0
        return UIColor(red: red, green: green, blue: blue, alpha: alpha)
    }
}
#endif
