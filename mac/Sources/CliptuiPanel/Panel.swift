import AppKit
import Combine
import SwiftUI

/// A borderless panel that can take keyboard focus without activating
/// cliptui: the app the user was in stays frontmost, so a paste lands
/// there (Spotlight/Alfred-style).
final class Panel: NSPanel {
    override var canBecomeKey: Bool { true }
    override var canBecomeMain: Bool { false }
}

@MainActor
final class PanelController: NSObject, NSWindowDelegate {

    let model = Model()
    private let panel: Panel
    private let chrome: Chrome
    private let preview: PreviewPanel
    private var changes: AnyCancellable?
    private var layoutQueued = false
    private var placing = false // our own setFrame, not a user drag

    /// Where the user last dragged the panel: its top-left corner, so a
    /// different font size (height) keeps the top edge where it was.
    private static let positionKey = "panelTopLeft"

    override init() {
        panel = Panel(
            contentRect: NSRect(origin: .zero, size: NSSize(width: 480, height: 340)),
            styleMask: [.borderless, .nonactivatingPanel, .fullSizeContentView],
            backing: .buffered, defer: false)
        chrome = Chrome(content: NSHostingView(rootView: PanelView(model: model)))
        preview = PreviewPanel(model: model)
        super.init()

        Chrome.configure(panel)
        panel.delegate = self
        panel.contentView = chrome.container

        // Any model change (selection, preview on/off, a fetched preview)
        // may move or resize the preview panel. Coalesced to one layout per
        // run-loop turn, after the change has landed.
        changes = model.objectWillChange.sink { [weak self] _ in
            guard let self, !self.layoutQueued else { return }
            self.layoutQueued = true
            DispatchQueue.main.async {
                self.layoutQueued = false
                self.layoutPreview()
            }
        }

        // Local monitor sees keys before SwiftUI does, so every key is ours.
        NSEvent.addLocalMonitorForEvents(matching: .keyDown) { [weak self] e in
            guard let self, e.window === self.panel else { return e }
            return self.handle(e) ? nil : e
        }
        // Drag the panel from anywhere on it (rows take no clicks).
        NSEvent.addLocalMonitorForEvents(matching: .leftMouseDown) { [weak self] e in
            guard let self, e.window === self.panel else { return e }
            self.panel.performDrag(with: e)
            return nil
        }
        model.loadConfig()
        HTMLView.compileBlocker()
    }

    func toggle() { panel.isVisible ? hide() : show() }

    func show() {
        model.reset()
        model.loadConfig()
        model.reload()
        place()
        panel.makeKeyAndOrderFront(nil)
        chrome.apply(to: panel, opacity: model.look.opacity, blur: model.look.blur)
        layoutPreview()
    }

    func hide() {
        preview.hide()
        panel.orderOut(nil)
    }

    private func layoutPreview() {
        let sf = panel.screen?.visibleFrame ?? NSScreen.main?.visibleFrame ?? .zero
        preview.update(beside: panel.frame, in: sf, panelVisible: panel.isVisible)
    }

    /// Clicking anywhere else closes the panel, like Spotlight.
    func windowDidResignKey(_ notification: Notification) { hide() }

    /// A drag moved the panel: remember where, and keep the preview beside it.
    func windowDidMove(_ notification: Notification) {
        guard !placing else { return }
        let f = panel.frame
        UserDefaults.standard.set([f.minX, f.maxY], forKey: Self.positionKey)
        layoutPreview()
    }

    /// Puts the list panel where the user last dragged it, if it still fits
    /// on a screen; otherwise centers it on the screen with the mouse. Its
    /// size never changes; the preview is a separate panel beside it.
    private func place() {
        let size = model.metrics.compact
        var frame: NSRect?
        if let p = UserDefaults.standard.array(forKey: Self.positionKey) as? [Double], p.count == 2 {
            let f = NSRect(x: p[0], y: p[1] - size.height, width: size.width, height: size.height)
            if NSScreen.screens.contains(where: { $0.visibleFrame.insetBy(dx: -1, dy: -1).contains(f) }) {
                frame = f
            }
        }
        if frame == nil {
            let screen = NSScreen.screens.first { NSMouseInRect(NSEvent.mouseLocation, $0.frame, false) }
                ?? NSScreen.main
            guard let vf = screen?.visibleFrame else { return }
            frame = NSRect(
                x: (vf.midX - size.width / 2).rounded(), y: (vf.midY - size.height / 2).rounded(),
                width: size.width, height: size.height)
        }
        placing = true
        panel.setFrame(frame!, display: true)
        placing = false
    }

    // MARK: keys

    private enum Key: UInt16 {
        case enter = 36, keypadEnter = 76, esc = 53, backspace = 51, tab = 48
        case down = 125, up = 126, left = 123, right = 124, pageDown = 121, pageUp = 116
    }

    /// The first key of a possible sequence (normal = "kj") typed into
    /// the filter, and when.
    private var seqFirst: Character?
    private var seqAt = Date.distantPast

    /// Two modes: normal (the list's keys) and insert (typing the filter).
    /// The keys come from the keymap ([keys] in actions.toml): search
    /// starts typing; normal (esc, ctrl+], kj) goes back, keeping the
    /// filter; paste pastes the highlighted match. In normal mode quit
    /// (esc) closes the panel.
    private func handle(_ e: NSEvent) -> Bool {
        let m = model
        let flags = e.modifierFlags.intersection(.deviceIndependentFlagsMask)
        if flags.contains(.command) { return false }
        let ctrl = flags.contains(.control)
        let key = Key(rawValue: e.keyCode)
        let ch = e.charactersIgnoringModifiers ?? ""

        // A delete waiting for confirmation takes the next key, whatever it is.
        if m.confirmingDelete != nil {
            m.answerDelete(!ctrl && (ch == "y" || ch == "d"))
            return true
        }
        // So does a clear asking for its span (1, 2; else cancels).
        if m.confirmingClear {
            m.answerClear(ctrl ? "" : ch)
            return true
        }

        if m.menu != nil { return handleMenu(e, key: key, ch: ch, ctrl: ctrl) }

        if m.searching {
            let first = seqFirst
            seqFirst = nil
            // Line editing first: it owns these whatever the keymap says.
            if key == .backspace && !ctrl { m.backspace(); return true }
            if ctrl && ch.lowercased() == "w" { m.deleteWord(); return true }
            if ctrl && ch.lowercased() == "u" { m.clearQuery(); return true }
            if let cmd = m.keys.command(for: e, insert: true) {
                // Moving (ctrl+n/p, arrows…) leaves insert mode, keeping the
                // filter, as in the TUI: the next j/k then moves, not types.
                if ["down", "up", "page_down", "page_up"].contains(cmd) { run("normal") }
                run(cmd)
                return true
            }
            // Other ctrl/alt keys, arrows and function keys aren't text.
            guard !ctrl, !flags.contains(.option), !flags.contains(.function),
                  let typed = e.characters, !typed.isEmpty,
                  typed.unicodeScalars.allSatisfy({ !CharacterSet.controlCharacters.contains($0) })
            else { return true }
            // The second key of a sequence, quickly: take the first back
            // out of the filter and leave it.
            if let f = first, typed.count == 1, Date().timeIntervalSince(seqAt) < Keymap.sequenceTimeout,
               m.keys.sequences.contains(String(f) + typed) {
                m.backspace()
                run("normal")
                return true
            }
            m.type(typed)
            if typed.count == 1, m.keys.sequences.contains(where: { $0.first == typed.first }) {
                seqFirst = typed.first
                seqAt = Date()
            }
            return true
        }

        m.setStatus(nil)
        if let cmd = m.keys.command(for: e, insert: false) {
            // A user action on open_url's key wins (o is often taken).
            if cmd == "open_url", !ctrl, let i = m.actions.firstIndex(where: { !$0.key.isEmpty && $0.key == ch }) {
                run(i)
            } else {
                run(cmd)
            }
            return true
        }
        if ctrl { return false }
        if let i = m.actions.firstIndex(where: { !$0.key.isEmpty && $0.key == ch }) {
            run(i)
        }
        return true
    }

    /// Runs a keymap command (config.DefaultKeys has them all).
    private func run(_ cmd: String) {
        let m = model
        let rows = Model.visibleRows
        switch cmd {
        case "down": m.move(1)
        case "up": m.move(-1)
        case "page_down": m.move(rows)
        case "page_up": m.move(-rows)
        case "top": m.select(0)
        case "bottom": m.select(m.shown.count - 1)
        case "normal": m.flushFilter(); m.searching = false
        case "search": m.searching = true
        case "paste": m.flushFilter(); m.searching = false; pick(paste: true)
        case "copy": pick(paste: false)
        case "preview": m.preview.toggle()
        case "pin": m.togglePin()
        case "delete": m.askDelete()
        case "menu":
            // From insert mode too: the menu acts on the highlighted match.
            if m.searching { m.flushFilter(); m.searching = false }
            m.openMenu()
        case "filter_text": m.toggleKind("text")
        case "filter_image": m.toggleKind("image")
        case "clear": m.askClear()
        case "open_url": if m.current?.rule == "url" { perform(.openURL) }
        case "quit": hide()
        default: break
        }
    }

    /// The actions menu: move with j/k or the arrows, enter runs, a
    /// shown key runs its entry directly, esc / tab / ← go back.
    private func handleMenu(_ e: NSEvent, key: Key?, ch: String, ctrl: Bool) -> Bool {
        let m = model
        guard let menu = m.menu else { return false }
        switch key {
        case .esc, .tab, .left: m.closeMenu(); return true
        case .right:
            if menu.indices.contains(m.menuSelected) { perform(menu[m.menuSelected]) }
            return true
        case .down: m.moveMenu(1); return true
        case .up: m.moveMenu(-1); return true
        case .enter, .keypadEnter:
            if menu.indices.contains(m.menuSelected) { perform(menu[m.menuSelected]) }
            return true
        default: break
        }
        if ctrl {
            switch ch {
            case "n": m.moveMenu(1)
            case "p": m.moveMenu(-1)
            case "c": hide()
            default: return false
            }
            return true
        }
        switch ch {
        case "j": m.moveMenu(1)
        case "k": m.moveMenu(-1)
        case "h": m.closeMenu()
        case "l":
            if menu.indices.contains(m.menuSelected) { perform(menu[m.menuSelected]) }
        case "q": hide()
        default:
            let cmd = m.keys.command(for: e, insert: false)
            if let entry = menu.first(where: { entry in
                if let c = entry.command { return c == cmd }
                return !ch.isEmpty && entry.key(m.keys) == ch
            }) { perform(entry) }
        }
        return true
    }

    private func perform(_ entry: MenuEntry) {
        let m = model
        m.closeMenu()
        guard let c = m.current else { return }
        switch entry {
        case .paste: pick(paste: true)
        case .copy: pick(paste: false)
        case .pin: m.togglePin()
        case .delete: m.askDelete()
        case .preview:
            m.preview.toggle()
        case .openURL:
            let s = c.text.trimmingCharacters(in: .whitespacesAndNewlines)
            if let url = URL(string: s), let scheme = url.scheme?.lowercased(), scheme == "http" || scheme == "https" {
                hide()
                NSWorkspace.shared.open(url)
            } else {
                m.setStatus("not a web URL", error: true)
            }
        case .openFile:
            hide()
            NSWorkspace.shared.open(URL(fileURLWithPath: c.image_path))
        case .reveal:
            hide()
            NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath: c.image_path)])
        case .user(let i, _): run(i)
        }
    }

    /// enter: copy, close, paste into the app the user came from.
    /// y: copy and close.
    private func pick(paste: Bool) {
        guard let c = model.current else { return }
        guard Paste.copy(c) else {
            model.setStatus("copy failed", error: true)
            return
        }
        hide()
        if paste {
            // Let the panel go away before the keystroke arrives.
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.12) { Paste.commandV() }
        }
    }

    /// Runs the i-th action from actions.toml on the selected clip. Its
    /// output goes to the status line, or (output = "copy" / "paste")
    /// becomes the clip.
    private func run(_ i: Int) {
        guard let c = model.current, model.actions.indices.contains(i) else { return }
        let a = model.actions[i]
        if let why = a.refusal(for: c) {
            model.setStatus(why, error: true)
            return
        }
        model.setStatus("\(a.label): running…")
        let id = c.id
        DispatchQueue.global().async {
            let result = Result { try Backend.runAction(index: i, id) }
            DispatchQueue.main.async {
                switch result {
                case .success(var out):
                    if a.output == "copy" || a.output == "paste" {
                        // One trailing newline is the command's, not the clip's.
                        if out.hasSuffix("\n") { out.removeLast() }
                        let pb = NSPasteboard.general
                        pb.clearContents()
                        pb.setString(out, forType: .string)
                        self.hide()
                        if a.output == "paste" {
                            DispatchQueue.main.asyncAfter(deadline: .now() + 0.12) { Paste.commandV() }
                        }
                        return
                    }
                    if a.quit { self.hide(); return }
                    let line = out.trimmingCharacters(in: .whitespacesAndNewlines)
                        .split(separator: "\n", maxSplits: 1).first.map(String.init) ?? ""
                    self.model.setStatus(line.isEmpty ? "\(a.label): done" : "\(a.label): \(line)")
                case .failure(let err):
                    self.model.setStatus("\(a.label): \(err)", error: true)
                }
            }
        }
    }
}
