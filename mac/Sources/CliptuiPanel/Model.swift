import AppKit
import ImageIO

// Model is the panel's state: the clip list, the filter, the selection
// and its scroll window, and whether the preview is shown. Mirrors the
// TUI's behavior so both front ends feel the same.
@MainActor
final class Model: ObservableObject {
    nonisolated static let visibleRows = 10

    @Published private(set) var all: [Clip] = []
    @Published private(set) var shown: [Clip] = []
    /// The search field's text and the parsed query.
    @Published private(set) var query = ""
    /// Typing a filter (after /); otherwise keys drive the list.
    @Published var searching = false
    /// The clip a delete is waiting on y/d to confirm.
    @Published private(set) var confirmingDelete: String?
    /// C asked which span to clear; the next key answers (answerClear).
    @Published private(set) var confirmingClear = false
    /// T / I narrow the list to "text" / "image" clips; nil shows all.
    @Published private(set) var kind: String?
    private(set) var search = SearchQuery("")
    @Published private(set) var selected = 0
    @Published private(set) var offset = 0
    @Published var preview = false
    @Published private(set) var status: String?
    @Published private(set) var statusIsError = false
    @Published private(set) var actions: [Action] = []
    @Published private(set) var metrics = Metrics(base: 15, gap: 4)
    @Published private(set) var look = Look()
    /// [keys] from actions.toml over the defaults.
    @Published private(set) var keys = Keymap(nil)

    /// The actions menu (tab) for the selected clip, when open.
    @Published private(set) var menu: [MenuEntry]?
    @Published private(set) var menuSelected = 0

    /// Output of rules' preview_cmd, by clip id, for this opening.
    @Published private(set) var fetched: [String: Fetched] = [:]

    private var imageSizes: [String: CGSize] = [:]
    private var fileSizes: [String: Int64] = [:]
    private var haystacks: [String: SearchQuery.Haystack] = [:]
    private var labels: [String: String] = [:]
    private var refilterQueued = false
    private var keepID: String? // clip to stay on after the queued refilter

    var current: Clip? { shown.indices.contains(selected) ? shown[selected] : nil }
    var window: ArraySlice<Clip> {
        shown[offset..<min(shown.count, offset + Self.visibleRows)]
    }

    /// Fresh state for each time the panel opens.
    func reset() {
        query = ""
        searching = true // open ready to type; esc drops to the list keys
        confirmingDelete = nil
        confirmingClear = false
        kind = nil
        search = SearchQuery("")
        preview = false
        status = nil
        selected = 0
        offset = 0
        menu = nil
        fetched = [:]
    }

    func reload(keeping id: String? = nil) {
        do {
            all = try Backend.list()
        } catch {
            all = []
            setStatus("\(error)", error: true)
        }
        haystacks = [:]
        labels = [:]
        refilter(keeping: id)
    }

    func loadConfig() {
        let cfg = Backend.config()
        actions = cfg.actions ?? []
        keys = Keymap(cfg.keys)
        metrics = Metrics(base: CGFloat(cfg.panel_font_size ?? 15), gap: CGFloat(cfg.panel_row_gap ?? 4))
        look = Look(opacity: cfg.panel_opacity ?? 0.7, blur: cfg.panel_blur ?? 20,
                    previewWidth: cfg.panel_preview_width ?? 800)
    }

    func setStatus(_ s: String?, error: Bool = false) {
        status = s
        statusIsError = error
    }

    // MARK: filtering

    /// Applies the search (see SearchQuery): best matches first, ties in
    /// history order (newest first).
    func refilter(keeping id: String? = nil) {
        search = SearchQuery(query)
        let base = kind.map { k in all.filter { $0.kind == k } } ?? all
        if search.isEmpty {
            shown = base
        } else {
            var ranked: [(Int, Int, Int, Clip)] = []
            for (i, c) in base.enumerated() {
                if let (weakest, sum) = search.rank(haystack(c)) {
                    ranked.append((-weakest, -sum, i, c))
                }
            }
            shown = ranked.sorted { ($0.0, $0.1, $0.2) < ($1.0, $1.1, $1.2) }.map { $0.3 }
        }
        if let id, let i = shown.firstIndex(where: { $0.id == id }) {
            select(i)
        } else {
            select(min(selected, max(0, shown.count - 1)))
        }
    }

    /// What the search sees for a clip: its text; an image's label and
    /// path; a masked clip's label and rule only, never the hidden text.
    private func haystack(_ c: Clip) -> SearchQuery.Haystack {
        if let h = haystacks[c.id] { return h }
        var tags = [c.kind]
        if let r = c.rule, !r.isEmpty { tags.append(r.lowercased()) }
        if c.pinned { tags.append("pinned") }
        let text: String
        if c.isMasked {
            text = label(c) + " " + (c.rule ?? "")
        } else if c.isImage {
            text = label(c) + " " + c.image_path
        } else {
            text = c.text
        }
        let h = SearchQuery.Haystack(text: text, tags: tags)
        haystacks[c.id] = h
        return h
    }

    /// Characters of a row's label the search matched (none for masked
    /// clips, whose label isn't what was searched).
    func highlights(_ c: Clip, label: String) -> Set<Int> {
        guard !search.terms.isEmpty, !c.isMasked else { return [] }
        return search.highlights(in: label)
    }

    // MARK: search field

    /// Typing goes to the end of the query. The field redraws at once;
    /// the list once this burst of keys (key repeat, a paste) is handled.
    func type(_ s: String) { setQuery(query + s) }

    func backspace() {
        guard !query.isEmpty else { return }
        setQuery(String(query.dropLast()))
    }

    /// ctrl-w: the last word, and the blanks after it.
    func deleteWord() {
        var q = Substring(query)
        while q.last?.isWhitespace == true { q = q.dropLast() }
        while let c = q.last, !c.isWhitespace { q = q.dropLast() }
        setQuery(String(q))
    }

    /// Drops the filter; the selection stays on the same clip.
    func clearQuery() { setQuery("", keeping: current?.id) }

    private func setQuery(_ q: String, keeping id: String? = nil) {
        guard q != query else { return }
        query = q
        status = nil
        if id != nil { keepID = id }
        guard !refilterQueued else { return }
        refilterQueued = true
        DispatchQueue.main.async { self.flushFilter() }
    }

    /// Applies a refilter still queued by typing now, so a pick right
    /// after the last keystroke takes a row of the current query.
    func flushFilter() {
        guard refilterQueued else { return }
        refilterQueued = false
        let id = keepID
        keepID = nil
        refilter(keeping: id)
    }

    // MARK: selection

    func select(_ i: Int) {
        guard !shown.isEmpty else { selected = 0; offset = 0; return }
        selected = max(0, min(i, shown.count - 1))
        // Scroll just enough to keep the selection in the visible rows.
        if selected < offset { offset = selected }
        if selected >= offset + Self.visibleRows { offset = selected - Self.visibleRows + 1 }
        offset = max(0, min(offset, shown.count - Self.visibleRows))
    }

    func move(_ by: Int) { select(selected + by) }

    // MARK: labels

    /// One line per clip: text with whitespace runs collapsed, images as
    /// their pixel size (read from the file header only).
    /// Cached per list load: rows redraw on every key.
    func label(_ c: Clip) -> String {
        if let l = labels[c.id] { return l }
        let l: String
        if c.isImage {
            if let s = imageSize(c.image_path) { l = "image \(Int(s.width))×\(Int(s.height))" } else { l = "image" }
        } else if c.isMasked {
            l = c.display ?? "••••••••"
        } else {
            // Only the start can show in a one-line row.
            l = c.text.prefix(1000).split(whereSeparator: { $0.isWhitespace }).joined(separator: " ")
        }
        labels[c.id] = l
        return l
    }

    func imageSize(_ path: String) -> CGSize? {
        if let s = imageSizes[path] { return s }
        guard let src = CGImageSourceCreateWithURL(URL(fileURLWithPath: path) as CFURL, nil),
              let props = CGImageSourceCopyPropertiesAtIndex(src, 0, nil) as? [CFString: Any],
              let w = props[kCGImagePropertyPixelWidth] as? Int,
              let h = props[kCGImagePropertyPixelHeight] as? Int
        else { return nil }
        let s = CGSize(width: w, height: h)
        imageSizes[path] = s
        return s
    }

    /// The second line of a row: what the clip is and how big, e.g.
    /// "text · 2 lines · 47 chars · copied 3×", "image · PNG · 184 KB",
    /// "masked by rule secret". Never shows any of a masked clip's text.
    func meta(_ c: Clip) -> String {
        if c.isMasked { return "masked by rule \(c.rule ?? "")" }
        var parts: [String]
        if c.isImage {
            parts = ["image"]
            let ext = (c.image_path as NSString).pathExtension.uppercased()
            if !ext.isEmpty { parts.append(ext) }
            if let n = fileSize(c.image_path) {
                parts.append(ByteCountFormatter.string(fromByteCount: n, countStyle: .file))
            }
        } else {
            parts = [c.rule.flatMap { $0.isEmpty ? nil : $0 } ?? "text"]
            let lines = c.text.split(omittingEmptySubsequences: false, whereSeparator: \.isNewline).count
            if lines > 1 { parts.append("\(lines) lines") }
            let n = c.text.count
            parts.append("\(n) char\(n == 1 ? "" : "s")")
        }
        if c.copy_count > 1 { parts.append("copied \(c.copy_count)×") }
        return parts.joined(separator: " · ")
    }

    private func fileSize(_ path: String) -> Int64? {
        if let n = fileSizes[path] { return n }
        guard let n = (try? FileManager.default.attributesOfItem(atPath: path))?[.size] as? Int64 else { return nil }
        fileSizes[path] = n
        return n
    }

    static func age(_ d: Date) -> String {
        let s = Date().timeIntervalSince(d)
        switch s {
        case ..<60: return "now"
        case ..<3600: return "\(Int(s / 60))m"
        case ..<86400: return "\(Int(s / 3600))h"
        case ..<(7 * 86400): return "\(Int(s / 86400))d"
        default:
            let f = DateFormatter()
            f.dateFormat = "MMM dd"
            return f.string(from: d)
        }
    }

    // MARK: mutations (through cliptui)

    func togglePin() {
        guard let c = current else { return }
        do {
            try Backend.togglePin(c.id)
            setStatus(c.pinned ? "unpinned" : "pinned")
            reload(keeping: c.id)
        } catch { setStatus("pin: \(error)", error: true) }
    }

    /// T / I: show only text / image clips; the same key again shows all.
    func toggleKind(_ k: String) {
        kind = kind == k ? nil : k
        refilter()
        select(0)
        switch kind {
        case "text": setStatus("showing text clips")
        case "image": setStatus("showing images")
        default: setStatus("showing all clips")
        }
    }

    /// The spans C offers, keyed 1... in order (no "all": CLI only).
    /// Same as clipops.ClearSpans in the Go side.
    static let clearSpans = ["5m", "15m"]

    /// C asks how far back to clear; the next key answers (answerClear).
    func askClear() {
        menu = nil
        confirmingClear = true
        setStatus(nil) // the footer shows the prompt (PanelView.clearPrompt)
    }

    func answerClear(_ ch: String) {
        confirmingClear = false
        let span: String?
        if let n = Int(ch), Self.clearSpans.indices.contains(n - 1) {
            span = Self.clearSpans[n - 1]
        } else {
            span = nil
        }
        guard let span else {
            setStatus("not cleared")
            return
        }
        do {
            let out = try Backend.clear(span)
            reload()
            select(0)
            setStatus(out + " (last \(span))")
        } catch { setStatus("clear: \(error)", error: true) }
    }

    /// d asks first; the next key answers (see answerDelete).
    func askDelete() {
        guard let c = current else { return }
        menu = nil
        confirmingDelete = c.id
    }

    /// y or d deletes the clip that was asked about; anything else keeps it.
    func answerDelete(_ yes: Bool) {
        let id = confirmingDelete
        confirmingDelete = nil
        guard yes, let id, current?.id == id else {
            setStatus("not deleted")
            return
        }
        deleteCurrent()
    }

    private func deleteCurrent() {
        guard let c = current else { return }
        do {
            try Backend.delete(c.id)
            all.removeAll { $0.id == c.id }
            let keep = selected
            refilter()
            select(keep) // lands on the next clip, or the new last one
            setStatus("deleted")
        } catch { setStatus("delete: \(error)", error: true) }
    }

    // MARK: actions menu

    func openMenu() {
        guard let c = current else { return }
        var m: [MenuEntry] = [.paste, .copy]
        if c.rule == "url" { m.append(.openURL) }
        if c.isImage { m += [.openFile, .reveal] }
        for (i, a) in actions.enumerated() where a.refusal(for: c) == nil {
            m.append(.user(i, a))
        }
        m += [.preview, .pin(c.pinned), .delete]
        menu = m
        menuSelected = 0
    }

    func closeMenu() { menu = nil }

    /// Companion mode: preview exactly this clip (sent by the terminal UI).
    func showOnly(_ c: Clip) {
        all = [c]
        shown = [c]
        selected = 0
        offset = 0
        menu = nil
        preview = true
    }

    func moveMenu(_ by: Int) {
        guard let m = menu, !m.isEmpty else { return }
        menuSelected = max(0, min(m.count - 1, menuSelected + by))
    }

    // MARK: fetched previews

    enum Fetched { case loading, done(String), failed(String) }

    /// Runs the selected clip's preview_cmd once per opening, off the
    /// main thread.
    func fetchPreview(for c: Clip) {
        guard c.fetches, fetched[c.id] == nil else { return }
        fetched[c.id] = .loading
        let id = c.id
        DispatchQueue.global().async {
            let r = Result { try Backend.preview(id) }
            DispatchQueue.main.async {
                switch r {
                case .success(let out): self.fetched[id] = .done(out)
                case .failure(let err): self.fetched[id] = .failed("\(err)")
                }
            }
        }
    }
}

/// One line in the actions menu: built-ins and the user's actions that
/// apply to the clip.
enum MenuEntry {
    case paste, copy, openURL, openFile, reveal, preview, delete
    case pin(Bool) // currently pinned?
    case user(Int, Action) // index in actions.toml

    var title: String {
        switch self {
        case .paste: return "Paste"
        case .copy: return "Copy"
        case .openURL: return "Open in browser"
        case .openFile: return "Open image"
        case .reveal: return "Reveal in Finder"
        case .preview: return "Toggle preview"
        case .delete: return "Delete"
        case .pin(let pinned): return pinned ? "Unpin" : "Pin"
        case .user(_, let a):
            // Capitalized to match the built-ins ("Copy", "Pin").
            let name = a.label.prefix(1).uppercased() + a.label.dropFirst()
            switch a.output {
            case "paste": return "\(name)  → paste"
            case "copy": return "\(name)  → copy"
            default: return name
            }
        }
    }

    /// Its command in the keymap, for a built-in the list has a key for.
    var command: String? {
        switch self {
        case .paste: return "paste"
        case .copy: return "copy"
        case .preview: return "preview"
        case .pin: return "pin"
        case .delete: return "delete"
        case .openURL: return "open_url"
        case .user, .openFile, .reveal: return nil
        }
    }

    /// The key that runs it from the list (and from the menu).
    func key(_ km: Keymap) -> String {
        if case .user(_, let a) = self { return a.key }
        return command.map { km.label($0) } ?? ""
    }
}

/// Every size in the panel, derived from the font size (panel_font_size).
struct Metrics: Equatable {
    let base: CGFloat
    /// Space between rows (panel_row_gap).
    var gap: CGFloat = 4

    var small: CGFloat { (base * 0.85).rounded() }
    var tiny: CGFloat { (base * 0.7).rounded() }
    var mono: CGFloat { base - 1 }
    var row: CGFloat { (base * 1.7).rounded() } // one-line rows (menu)
    var clipRow: CGFloat { (base * 52 / 15).rounded() } // two-line clip rows
    var tile: CGFloat { (base * 32 / 15).rounded() } // a clip row's icon tile
    var meta: CGFloat { (base * 0.8).rounded() } // a clip row's second line
    var header: CGFloat { (base * 2.4).rounded() } // the search field
    var footerLine: CGFloat { (small * 1.5).rounded() }
    var footer: CGFloat { footerLine * 2 } // key hints take two lines

    static let padding: CGFloat = 10, spacing: CGFloat = 6

    var compact: NSSize {
        let rows = CGFloat(Model.visibleRows)
        let h = rows * clipRow + (rows - 1) * gap + header + footer + 2 * Self.spacing + 2 * Self.padding
        return NSSize(width: (base * 32).rounded(), height: h)
    }
}

/// The panels' background (actions.toml panel_opacity / panel_blur) and
/// how wide the preview panel may get.
struct Look: Equatable {
    var opacity = 0.7
    var blur = 20
    var previewWidth = 800
}
