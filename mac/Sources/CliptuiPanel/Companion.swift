import AppKit
import CoreGraphics

// Preview companion for the terminal UI. `cliptui` running in kitty
// connects to a unix socket here and sends, one JSON object per line,
//
//	{"op":"show","window":<kitty's OS window id>,"clip":{...}}
//	{"op":"hide"}
//
// and this shows the same floating preview panel the hotkey panel uses,
// beside that terminal window. It follows the window when it moves, and
// hides while the window is gone, off screen, or its app isn't frontmost
// (so switching apps never leaves a preview floating over them).

private struct Message: Decodable {
    let op: String
    let window: Int?
    let clip: Clip?
    var dock: Dock? = nil
}

/// Where the TUI's blank preview pane is: the terminal grid's size in
/// cells and pixels, and the pane's cells within it.
private struct Dock: Decodable, Equatable {
    let cols, rows, xpixel, ypixel: Int
    let col, row, w, h: Int
}

/// $CLIPTUI_PREVIEW_SOCK, else preview.sock in cliptui's data directory:
/// the same path the Go side computes.
private func socketPath() -> String {
    let env = ProcessInfo.processInfo.environment
    if let p = env["CLIPTUI_PREVIEW_SOCK"], !p.isEmpty { return p }
    let dir = env["CLIPTUI_DATA_DIR"].flatMap { $0.isEmpty ? nil : $0 }
        ?? FileManager.default.homeDirectoryForCurrentUser.path + "/.local/share/cliptui"
    return dir + "/preview.sock"
}

@MainActor
final class Companion {
    private let model = Model()
    private let preview: PreviewPanel
    private var window: CGWindowID = 0
    private var dock: Dock?
    private var wanted = false
    private var owner: Int32 = -1 // the connection whose show is on screen
    private var timer: Timer?

    init() {
        preview = PreviewPanel(model: model)
        model.loadConfig()
        SocketServer.start(path: socketPath(), onLine: { [weak self] conn, line in
            guard let msg = try? JSONDecoder().decode(Message.self, from: line) else { return }
            DispatchQueue.main.async { MainActor.assumeIsolated { self?.handle(msg, from: conn) } }
        }, onClose: { [weak self] conn in
            // cliptui exited without saying hide (killed, crashed): the
            // preview it asked for goes with it.
            DispatchQueue.main.async {
                MainActor.assumeIsolated {
                    if self?.owner == conn { self?.handle(Message(op: "hide", window: nil, clip: nil), from: conn) }
                }
            }
        })
    }

    private func handle(_ msg: Message, from conn: Int32) {
        switch msg.op {
        case "show":
            guard let w = msg.window, let c = msg.clip else { return }
            if !wanted { model.loadConfig() } // pick up look changes once per session
            window = CGWindowID(w)
            dock = msg.dock
            wanted = true
            owner = conn
            model.showOnly(c)
            layout()
            if timer == nil {
                timer = Timer.scheduledTimer(withTimeInterval: 0.25, repeats: true) { _ in
                    MainActor.assumeIsolated { self.layout() }
                }
            }
        case "hide":
            // Another terminal's cliptui saying hide doesn't hide this one's.
            if owner != conn && wanted { return }
            wanted = false
            timer?.invalidate()
            timer = nil
            preview.hide()
        default:
            break
        }
    }

    /// Places the preview beside the terminal window, or hides it while
    /// that window can't be seen.
    private func layout() {
        guard wanted,
              let info = (CGWindowListCopyWindowInfo([.optionIncludingWindow], window) as? [[String: Any]])?.first,
              (info[kCGWindowIsOnscreen as String] as? Bool) == true,
              let b = info[kCGWindowBounds as String] as? NSDictionary,
              let cg = CGRect(dictionaryRepresentation: b),
              let pid = info[kCGWindowOwnerPID as String] as? pid_t,
              NSWorkspace.shared.frontmostApplication?.processIdentifier == pid,
              let primary = NSScreen.screens.first
        else {
            preview.hide()
            return
        }
        // CG bounds are top-left based on the primary screen; AppKit frames
        // are bottom-left based.
        let frame = NSRect(x: cg.minX, y: primary.frame.maxY - cg.maxY, width: cg.width, height: cg.height)
        let screen = NSScreen.screens.first { $0.frame.contains(NSPoint(x: frame.midX, y: frame.midY)) } ?? primary
        guard let d = dock, d.cols > 0, d.rows > 0, d.xpixel > 0, d.ypixel > 0 else {
            preview.update(beside: frame, in: screen.visibleFrame, panelVisible: true)
            return
        }
        // Docked: over the TUI's pane. kitty reports the grid in device
        // pixels and centers it in the window (no titlebar here; margins
        // and leftover pixels split evenly), so the grid's origin is
        // half the slack in from the window's edges.
        let scale = screen.backingScaleFactor
        let gridW = CGFloat(d.xpixel) / scale, gridH = CGFloat(d.ypixel) / scale
        let left = cg.minX + (cg.width - gridW) / 2
        let top = cg.minY + (cg.height - gridH) / 2
        let cw = gridW / CGFloat(d.cols), ch = gridH / CGFloat(d.rows)
        let pane = CGRect(x: left + CGFloat(d.col) * cw, y: top + CGFloat(d.row) * ch,
                          width: CGFloat(d.w) * cw, height: CGFloat(d.h) * ch)
        preview.show(at: NSRect(x: pane.minX.rounded(), y: (primary.frame.maxY - pane.maxY).rounded(),
                                width: pane.width.rounded(), height: pane.height.rounded()))
    }
}

/// A minimal unix-socket server: one thread accepting, one per client
/// reading newline-separated messages. The socket is created 0600, so
/// only this user's processes can connect.
enum SocketServer {
    static func start(path: String, onLine: @escaping @Sendable (Int32, Data) -> Void,
                      onClose: @escaping @Sendable (Int32) -> Void) {
        let fd = socket(AF_UNIX, SOCK_STREAM, 0)
        guard fd >= 0 else { return }
        var addr = sockaddr_un()
        addr.sun_family = sa_family_t(AF_UNIX)
        let bytes = Array(path.utf8)
        guard bytes.count < MemoryLayout.size(ofValue: addr.sun_path) else {
            FileHandle.standardError.write("cliptui-panel: socket path too long: \(path)\n".data(using: .utf8)!)
            close(fd)
            return
        }
        withUnsafeMutableBytes(of: &addr.sun_path) { raw in
            raw.copyBytes(from: bytes)
            raw[bytes.count] = 0
        }
        try? FileManager.default.createDirectory(
            atPath: (path as NSString).deletingLastPathComponent, withIntermediateDirectories: true)
        unlink(path) // a stale socket from a previous run
        let old = umask(0o077)
        let bound = withUnsafePointer(to: &addr) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                bind(fd, $0, socklen_t(MemoryLayout<sockaddr_un>.size))
            }
        }
        umask(old)
        guard bound == 0, listen(fd, 8) == 0 else {
            FileHandle.standardError.write("cliptui-panel: can't listen on \(path)\n".data(using: .utf8)!)
            close(fd)
            return
        }
        Thread.detachNewThread {
            var next: Int32 = 0
            while true {
                let client = accept(fd, nil, nil)
                if client < 0 { continue }
                next += 1
                let id = next // fds get reused; ids don't
                Thread.detachNewThread {
                    read(client, id, onLine)
                    close(client)
                    onClose(id)
                }
            }
        }
    }

    /// Reads lines until the client goes away, tagging each with the
    /// client's id.
    private static func read(_ fd: Int32, _ id: Int32, _ onLine: @Sendable (Int32, Data) -> Void) {
        var buf = Data()
        var chunk = [UInt8](repeating: 0, count: 64 * 1024)
        while true {
            let n = Darwin.read(fd, &chunk, chunk.count)
            if n <= 0 { return }
            buf.append(chunk, count: n)
            while let nl = buf.firstIndex(of: 0x0A) {
                let line = buf[buf.startIndex..<nl]
                buf.removeSubrange(buf.startIndex...nl)
                if !line.isEmpty { onLine(id, Data(line)) }
            }
            if buf.count > 32 << 20 { return } // a runaway client
        }
    }
}
