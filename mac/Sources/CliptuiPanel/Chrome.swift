import AppKit
import SwiftUI

/// The look both panels share: a rounded, see-through dark tint over a
/// real background blur (the same window-server blur kitty uses for
/// background_blur), with `content` on top.
@MainActor
final class Chrome {
    static let radius: CGFloat = 12
    static let tintColor = NSColor(calibratedWhite: 0.11, alpha: 1)

    let container = NSView()
    private let tint = NSView()

    init(content: NSView) {
        container.wantsLayer = true
        container.layer?.cornerRadius = Self.radius
        container.layer?.cornerCurve = .continuous
        container.layer?.masksToBounds = true

        tint.wantsLayer = true
        tint.autoresizingMask = [.width, .height]
        container.addSubview(tint)

        content.translatesAutoresizingMaskIntoConstraints = false
        container.addSubview(content)
        NSLayoutConstraint.activate([
            content.leadingAnchor.constraint(equalTo: container.leadingAnchor),
            content.trailingAnchor.constraint(equalTo: container.trailingAnchor),
            content.topAnchor.constraint(equalTo: container.topAnchor),
            content.bottomAnchor.constraint(equalTo: container.bottomAnchor),
        ])
    }

    /// opacity: the tint's alpha (1 = solid). blur: radius in points, 0 = none.
    func apply(to window: NSWindow, opacity: Double, blur: Int) {
        tint.frame = container.bounds
        tint.layer?.backgroundColor = Self.tintColor.withAlphaComponent(opacity).cgColor
        Blur.set(window, radius: blur)
    }

    static func configure(_ w: NSPanel) {
        w.isFloatingPanel = true
        w.level = .floating
        w.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary, .transient]
        w.backgroundColor = .clear
        w.isOpaque = false
        w.hasShadow = true
        w.hidesOnDeactivate = false
        w.isReleasedWhenClosed = false
        w.appearance = NSAppearance(named: .darkAqua)
    }
}

/// Window-server background blur. It's private API (CoreGraphics'
/// CGSSetWindowBackgroundBlurRadius, what kitty and iTerm2 use), looked up
/// at runtime: if it's ever missing, the panels are just unblurred.
enum Blur {
    private typealias ConnFn = @convention(c) () -> Int32
    private typealias SetFn = @convention(c) (Int32, Int32, Int32) -> Int32

    private static let fns: (ConnFn, SetFn)? = {
        let rtldDefault = UnsafeMutableRawPointer(bitPattern: -2)
        guard let c = dlsym(rtldDefault, "CGSDefaultConnectionForThread"),
              let s = dlsym(rtldDefault, "CGSSetWindowBackgroundBlurRadius")
        else { return nil }
        return (unsafeBitCast(c, to: ConnFn.self), unsafeBitCast(s, to: SetFn.self))
    }()

    @MainActor static func set(_ window: NSWindow, radius: Int) {
        guard let (conn, setRadius) = fns, window.windowNumber > 0 else { return }
        _ = setRadius(conn(), Int32(window.windowNumber), Int32(max(0, radius)))
    }
}

/// Never takes focus, so the list panel stays key and keeps the keys.
final class PreviewWindow: NSPanel {
    override var canBecomeKey: Bool { false }
    override var canBecomeMain: Bool { false }
}

/// The preview, in its own panel beside the list (left or right,
/// whichever has room, tops aligned), like tabswitcher's window preview. Images get a
/// panel shaped to their aspect ratio; text and HTML a fixed box.
@MainActor
final class PreviewPanel {
    private let window: PreviewWindow
    private let chrome: Chrome
    private let model: Model
    private let shown = Shown()
    private let gap: CGFloat = 12
    private let margin: CGFloat = 24
    private let pad: CGFloat = 12

    init(model: Model) {
        self.model = model
        window = PreviewWindow(
            contentRect: NSRect(x: 0, y: 0, width: 600, height: 400),
            styleMask: [.borderless, .nonactivatingPanel, .fullSizeContentView],
            backing: .buffered, defer: false)
        Chrome.configure(window)
        // Clicks go through: a click elsewhere should close cliptui, and
        // the preview isn't interactive.
        window.ignoresMouseEvents = true

        let host = NSHostingView(rootView: PreviewPanelView(model: model, shown: shown))
        chrome = Chrome(content: host)
        window.contentView = chrome.container
    }

    func hide() {
        window.orderOut(nil)
        shown.on = false
    }

    /// Shows the preview at exactly frame: docked over the terminal UI's
    /// pane inside its kitty window.
    func show(at frame: NSRect) {
        guard model.current != nil else { hide(); return }
        shown.on = true
        if window.frame != frame { window.setFrame(frame, display: true) }
        if !window.isVisible { window.orderFrontRegardless() }
        chrome.apply(to: window, opacity: model.look.opacity, blur: model.look.blur)
    }

    /// Shows the selected clip's preview beside `main`, or hides it.
    func update(beside main: NSRect, in sf: NSRect, panelVisible: Bool) {
        guard panelVisible, model.preview, let c = model.current else { hide(); return }
        let maxW = CGFloat(model.look.previewWidth)
        let rightSpace = sf.maxX - main.maxX - gap - margin
        let leftSpace = main.minX - sf.minX - gap - margin
        let onRight = rightSpace >= min(maxW, leftSpace)
        let boxW = max(200, min(maxW, onRight ? rightSpace : leftSpace))
        // Top-aligned with the list, growing down: as tall as the screen
        // below the list's top allows.
        let boxH = min(main.maxY - sf.minY - margin, max(main.height, boxW * 0.75))

        var size: NSSize
        if c.isImage, let img = model.imageSize(c.image_path), img.width > 0, img.height > 0 {
            let meta = (model.metrics.small * 1.6).rounded() + 8
            let scale = min(1, (boxW - 2 * pad) / img.width, (boxH - 2 * pad - meta) / img.height)
            size = NSSize(width: max(240, (img.width * scale).rounded() + 2 * pad),
                          height: (img.height * scale).rounded() + 2 * pad + meta)
        } else if c.isMasked {
            size = NSSize(width: min(boxW, 520), height: (model.metrics.base * 7).rounded())
        } else {
            size = NSSize(width: boxW, height: boxH)
        }

        let x = onRight ? main.maxX + gap : main.minX - gap - size.width
        let y = max(main.maxY - size.height, sf.minY + margin)
        let frame = NSRect(x: x.rounded(), y: y.rounded(), width: size.width, height: size.height)
        shown.on = true
        if window.frame != frame { window.setFrame(frame, display: true) }
        if !window.isVisible { window.orderFrontRegardless() }
        chrome.apply(to: window, opacity: model.look.opacity, blur: model.look.blur)
    }
}

/// Whether the preview window is on screen. While it isn't, its view
/// draws nothing, so a hidden preview never decodes images or loads HTML.
final class Shown: ObservableObject {
    @Published var on = false
}

struct PreviewPanelView: View {
    @ObservedObject var model: Model
    @ObservedObject var shown: Shown

    var body: some View {
        Group { if shown.on { PreviewView(model: model) } }
            .padding(12)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            .font(.system(size: model.metrics.base))
    }
}
