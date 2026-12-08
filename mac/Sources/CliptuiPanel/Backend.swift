import Foundation

// Backend runs the `cliptui` binary, which owns the store, the iCloud
// mirror and user actions. The panel never touches the database itself.

struct Clip: Decodable, Identifiable, Equatable {
    let id: String
    let kind: String
    let text: String
    let image_path: String
    let pinned: Bool
    let created_at: Int
    let updated_at: Int
    let copy_count: Int
    // From the first matching rule (optional so an older cliptui binary
    // without rules still decodes).
    let rule: String?
    let masked: Bool?
    let display: String?
    let preview: String?
    let fetch: Bool?

    var isImage: Bool { kind == "image" }
    var isMasked: Bool { masked ?? false }
    var isHTML: Bool { preview == "html" }
    var fetches: Bool { fetch ?? false }
    /// What the filter matches against, same as the TUI: text, or the
    /// image's path.
    var filterValue: String { isImage ? image_path : text }
    var updated: Date { Date(timeIntervalSince1970: TimeInterval(updated_at)) }
}

struct Action: Decodable {
    let key: String
    let name: String
    let when: String
    let rule: String?
    let output: String?
    let quit: Bool

    var label: String { name.isEmpty ? key : name }

    /// Why it can't run on c, or nil if it can (same check as cliptui's).
    func refusal(for c: Clip) -> String? {
        if !when.isEmpty && when != c.kind { return "\(label): only for \(when) clips" }
        if let r = rule, !r.isEmpty, r != (c.rule ?? "") { return "\(label): only for \(r) clips" }
        return nil
    }
}

struct PanelConfig: Decodable {
    let actions: [Action]?
    let panel_font_size: Double?
    let panel_opacity: Double?
    let panel_blur: Int?
    let panel_preview_width: Int?
    let panel_row_gap: Int?
    let keys: [String: [String]]?
}

enum Backend {
    /// $CLIPTUI_BIN, else the installed binary.
    static var binary: String {
        if let b = ProcessInfo.processInfo.environment["CLIPTUI_BIN"], !b.isEmpty { return b }
        let home = FileManager.default.homeDirectoryForCurrentUser.path
        for p in ["\(home)/.local/bin/cliptui", "/opt/homebrew/bin/cliptui", "/usr/local/bin/cliptui"]
        where FileManager.default.isExecutableFile(atPath: p) {
            return p
        }
        return "cliptui"
    }

    struct Failure: Error, CustomStringConvertible {
        let description: String
    }

    /// Runs `cliptui args...` and returns stdout, or throws with its
    /// stderr (or stdout) when it exits non-zero.
    static func run(_ args: [String]) throws -> Data {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: binary)
        p.arguments = args
        let out = Pipe(), err = Pipe()
        p.standardOutput = out
        p.standardError = err
        // Not waitUntilExit: it spins the caller's run loop and, on the
        // main thread, returned ~230ms after the child had exited: twice
        // per opening (config, list).
        let done = DispatchSemaphore(value: 0)
        p.terminationHandler = { _ in done.signal() }
        try p.run()
        let data = out.fileHandleForReading.readDataToEndOfFile()
        let errData = err.fileHandleForReading.readDataToEndOfFile()
        done.wait()
        if p.terminationStatus != 0 {
            var msg = String(decoding: errData.isEmpty ? data : errData, as: UTF8.self)
                .trimmingCharacters(in: .whitespacesAndNewlines)
            if msg.isEmpty { msg = "cliptui \(args.first ?? "") failed" }
            throw Failure(description: msg)
        }
        return data
    }

    static func list() throws -> [Clip] {
        try JSONDecoder().decode([Clip].self, from: run(["list"]))
    }

    static func config() -> PanelConfig {
        (try? JSONDecoder().decode(PanelConfig.self, from: run(["config"]))) ?? PanelConfig(actions: nil, panel_font_size: nil, panel_opacity: nil, panel_blur: nil, panel_preview_width: nil, panel_row_gap: nil, keys: nil)
    }

    static func togglePin(_ id: String) throws { _ = try run(["pin", id]) }
    static func delete(_ id: String) throws { _ = try run(["delete", id]) }
    /// `cliptui clear SPAN`: drops unpinned clips copied in the last SPAN
    /// (or all); returns its "cleared N clips" line.
    static func clear(_ span: String) throws -> String {
        String(decoding: try run(["clear", span]), as: UTF8.self)
            .trimmingCharacters(in: .whitespacesAndNewlines)
    }

    /// Runs the index-th action from actions.toml; returns its stdout.
    static func runAction(index: Int, _ id: String) throws -> String {
        String(decoding: try run(["run-action", "#\(index)", id]), as: UTF8.self)
    }

    /// Runs the clip's rule's preview_cmd (a fetcher) and returns its output.
    static func preview(_ id: String) throws -> String {
        String(decoding: try run(["preview", id]), as: UTF8.self)
    }
}
