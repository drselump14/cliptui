import AppKit

/// The list's commands and their keys: [keys] in actions.toml over the
/// defaults, resolved by `cliptui config` (config.ResolveKeys), so the
/// panel and the TUI share them. Keys come canonical: "j", "G",
/// "ctrl+]", "ctrl+alt+x", "enter", "esc", "space", "pgdown", or a
/// two-character sequence like "kj" (normal only).
struct Keymap {
    /// Commands that also work while typing a filter, through keys that
    /// don't type text (nor left/right, which belong to the filter text);
    /// earlier ones win a shared key (esc: normal, not quit).
    static let insertCommands = ["normal", "paste", "down", "up", "page_down", "page_up", "preview", "menu", "quit"]
    /// Sequences' second key must follow the first within this (config.SequenceTimeout).
    static let sequenceTimeout: TimeInterval = 0.3

    private struct Spec {
        let ctrl, alt, shift: Bool
        let base: String // a named key or one character
    }

    private var keys: [String: [String]] = [:]
    private var normal: [(Spec, String)] = []
    private var insert: [(Spec, String)] = []
    /// Two-character sequences for normal, like "kj".
    private(set) var sequences: [String] = []

    init(_ dict: [String: [String]]?) {
        keys = dict ?? Self.defaults
        for (cmd, ks) in keys where cmd != "normal" {
            for k in ks { if let s = Self.parse(k) { normal.append((s, cmd)) } }
        }
        for cmd in Self.insertCommands {
            for k in keys[cmd] ?? [] {
                if cmd == "normal", Self.isSequence(k) { sequences.append(k); continue }
                if let s = Self.parse(k), !Self.typesText(s), s.base != "left", s.base != "right" { insert.append((s, cmd)) }
            }
        }
    }

    /// The command e's key runs, in the list (insert false) or while
    /// typing a filter.
    func command(for e: NSEvent, insert typing: Bool) -> String? {
        (typing ? insert : normal).first { Self.matches($0.0, e) }?.1
    }

    /// How the footer and the menu show cmd's key: its first plain
    /// character if it has one, else its first key; "" if unbound.
    func label(_ cmd: String) -> String {
        let ks = keys[cmd] ?? []
        if let k = ks.first(where: { $0.count == 1 }) { return k }
        return ks.first.map(Self.short) ?? ""
    }

    /// cmd's key while typing a filter: its first key that doesn't type
    /// text (or, for normal, a sequence); "" if none.
    func insertLabel(_ cmd: String) -> String {
        let ks = keys[cmd] ?? []
        if let k = ks.first(where: { k in Self.parse(k).map { !Self.typesText($0) } ?? false }) { return Self.short(k) }
        return cmd == "normal" ? sequences.first ?? "" : ""
    }

    private static func short(_ k: String) -> String {
        switch k {
        case "enter": return "↵"
        case "space": return "␣"
        default:
            return k.replacingOccurrences(of: "ctrl+", with: "^")
                .replacingOccurrences(of: "alt+", with: "⌥")
                .replacingOccurrences(of: "shift+", with: "⇧")
        }
    }

    /// Labels of several commands joined, e.g. "j/k" for down and up.
    func labels(_ cmds: String...) -> String {
        cmds.map { label($0) }.filter { !$0.isEmpty }.joined(separator: "/")
    }

    // MARK: parsing and matching

    private static let named: [String: [UInt16]] = [
        "enter": [36, 76], "esc": [53], "tab": [48], "backspace": [51], "space": [49],
        "up": [126], "down": [125], "left": [123], "right": [124],
        "pgup": [116], "pgdown": [121], "home": [115], "end": [119],
    ]

    private static func isSequence(_ k: String) -> Bool {
        k.count == 2 && !k.contains("+") && named[k] == nil
    }

    private static func parse(_ k: String) -> Spec? {
        var rest = Substring(k)
        var ctrl = false, alt = false, shift = false
        while let i = rest.firstIndex(of: "+"), i != rest.startIndex, rest.index(after: i) != rest.endIndex {
            switch rest[..<i] {
            case "ctrl": ctrl = true
            case "alt": alt = true
            case "shift": shift = true
            default: return nil
            }
            rest = rest[rest.index(after: i)...]
        }
        let base = String(rest)
        guard named[base] != nil || base.count == 1 else { return nil }
        return Spec(ctrl: ctrl, alt: alt, shift: shift, base: base)
    }

    private static func typesText(_ s: Spec) -> Bool {
        !s.ctrl && !s.alt && (s.base == "space" || named[s.base] == nil)
    }

    private static func matches(_ s: Spec, _ e: NSEvent) -> Bool {
        let f = e.modifierFlags.intersection(.deviceIndependentFlagsMask)
        guard s.ctrl == f.contains(.control), s.alt == f.contains(.option) else { return false }
        if let codes = named[s.base] {
            return codes.contains(e.keyCode) && s.shift == f.contains(.shift)
        }
        // A character: shift is in it already ("G"); ctrl+ ignores case.
        guard let ch = e.charactersIgnoringModifiers, !f.contains(.function) else { return false }
        return s.ctrl ? ch.lowercased() == s.base : ch == s.base
    }

    /// Used only if `cliptui config` gives no keys (an older binary).
    private static let defaults: [String: [String]] = [
        "down": ["j", "down", "ctrl+n", "ctrl+j"], "up": ["k", "up", "ctrl+p", "ctrl+k"],
        "page_down": ["ctrl+d", "pgdown"], "page_up": ["ctrl+u", "ctrl+b", "pgup"],
        "top": ["g", "home"], "bottom": ["G", "end"], "paste": ["enter"], "copy": ["y"],
        "preview": ["v", "ctrl+v"], "pin": ["P"], "delete": ["d"], "menu": ["tab", "l", "right", "ctrl+f"],
        "search": ["i", "/"], "normal": ["esc", "ctrl+]", "kj"], "filter_text": ["T"],
        "filter_image": ["I"], "clear": ["C"], "open_url": ["o"], "quit": ["q", "esc", "ctrl+c"],
    ]
}
