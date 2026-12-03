import AppKit
import ApplicationServices

enum Paste {
    /// Puts the clip on the general pasteboard: text as a string, images
    /// as PNG (plus TIFF, which some older apps only read).
    static func copy(_ c: Clip) -> Bool {
        let pb = NSPasteboard.general
        pb.clearContents()
        if c.isImage {
            guard let data = FileManager.default.contents(atPath: c.image_path) else { return false }
            var ok = pb.setData(data, forType: .png)
            if let tiff = NSImage(data: data)?.tiffRepresentation {
                ok = pb.setData(tiff, forType: .tiff) || ok
            }
            return ok
        }
        return pb.setString(c.text, forType: .string)
    }

    /// Sends ⌘V to the frontmost app. The panel never activates cliptui,
    /// so the frontmost app is still the one the user was typing in.
    /// Synthetic keystrokes need the Accessibility permission; without it
    /// this falls back to Hammerspoon's CLI, which already has it.
    static func commandV() {
        if AXIsProcessTrusted() {
            let src = CGEventSource(stateID: .combinedSessionState)
            let vKey: CGKeyCode = 9
            for down in [true, false] {
                let e = CGEvent(keyboardEventSource: src, virtualKey: vKey, keyDown: down)
                e?.flags = .maskCommand
                e?.post(tap: .cghidEventTap)
            }
            return
        }
        for hs in ["/opt/homebrew/bin/hs", "/usr/local/bin/hs"]
        where FileManager.default.isExecutableFile(atPath: hs) {
            let p = Process()
            p.executableURL = URL(fileURLWithPath: hs)
            p.arguments = ["-c", #"hs.eventtap.keyStroke({"cmd"}, "v", 0)"#]
            // Not awaited: the panel is already hidden and nothing depends on it.
            try? p.run()
            return
        }
    }
}
