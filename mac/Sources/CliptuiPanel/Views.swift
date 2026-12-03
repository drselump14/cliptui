import SwiftUI

// Colors follow the TUI (and notif-tui): green selection bar, muted gray
// secondary text, blue text marker, yellow image marker and pin.
extension Color {
    static let barGreen = Color(red: 0xB3 / 255, green: 0xCB / 255, blue: 0x74 / 255)
    static let barText = Color(red: 0x39 / 255, green: 0x39 / 255, blue: 0x39 / 255)
    static let textKind = Color(red: 0x7A / 255, green: 0xA2 / 255, blue: 0xF7 / 255)
    static let imageKind = Color(red: 0xFF / 255, green: 0xD0 / 255, blue: 0x80 / 255)
    // Two-line rows (design C2): dark text and olive secondary text on the
    // green bar, gray icons and meta elsewhere.
    static let onBar = Color(red: 0x2A / 255, green: 0x2A / 255, blue: 0x2A / 255)
    static let onBarDim = Color(red: 0x3A / 255, green: 0x44 / 255, blue: 0x22 / 255)
    static let iconGray = Color(red: 0xA1 / 255, green: 0xA1 / 255, blue: 0xA6 / 255)
    static let metaGray = Color(red: 0x8E / 255, green: 0x8E / 255, blue: 0x93 / 255)
    static let keyGlyph = Color(red: 0xEC / 255, green: 0xEC / 255, blue: 0xEC / 255)
    static let danger = Color(red: 0xE5 / 255, green: 0x5B / 255, blue: 0x55 / 255)
}

struct PanelView: View {
    @ObservedObject var model: Model

    var body: some View {
        VStack(alignment: .leading, spacing: Metrics.spacing) {
            header
            Group {
                if let menu = model.menu {
                    MenuView(model: model, entries: menu)
                } else {
                    list
                }
            }
            .frame(maxHeight: .infinity, alignment: .top)
            footer
        }
        .padding(Metrics.padding)
        .font(.system(size: model.metrics.base))
    }

    /// The search field: a rounded well, outlined green while typing.
    private var header: some View {
        HStack(spacing: 8) {
            Image(systemName: "magnifyingglass")
                .font(.system(size: model.metrics.base, weight: .medium))
                .foregroundStyle(Color.iconGray)
            Text(fieldText)
                .lineLimit(1)
                .truncationMode(.head)
            Spacer(minLength: 8)
            Text(position).foregroundStyle(Color.iconGray).font(.system(size: model.metrics.small).monospacedDigit())
        }
        .padding(.horizontal, 12)
        .frame(height: model.metrics.header)
        .background(Color.white.opacity(0.07), in: RoundedRectangle(cornerRadius: 10))
        .overlay(
            RoundedRectangle(cornerRadius: 10)
                .strokeBorder(model.searching ? Color.barGreen.opacity(0.8) : Color.white.opacity(0.1),
                              lineWidth: model.searching ? 1.5 : 1)
        )
    }

    /// The query; while typing, a cursor bar at its end.
    private var fieldText: AttributedString {
        var out = AttributedString(model.query)
        if model.searching {
            var bar = AttributedString("▏")
            bar.foregroundColor = .barGreen
            out += bar
        }
        if model.query.isEmpty {
            var hint = AttributedString(model.searching ? "type to filter" : "i to search")
            hint.foregroundColor = .metaGray
            out += hint
        }
        return out
    }

    private var position: String {
        let n = model.shown.count
        guard n > Model.visibleRows else { return "\(n) clip\(n == 1 ? "" : "s")" }
        return "\(model.offset + 1)–\(min(n, model.offset + Model.visibleRows)) of \(n)"
    }

    private var list: some View {
        VStack(spacing: model.metrics.gap) {
            if model.shown.isEmpty {
                Text(model.query.isEmpty ? "No clips yet. Is the daemon running? (cliptui serve)" : "No matches.")
                    .foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.vertical, 4)
            }
            ForEach(Array(model.window.enumerated()), id: \.element.id) { i, clip in
                Row(model: model, clip: clip, selected: model.offset + i == model.selected)
            }
        }
    }

    private var footer: some View {
        Group {
            if model.confirmingDelete != nil {
                confirmBar
            } else if let s = model.status {
                Text(s).foregroundStyle(model.statusIsError ? Color.red : Color.barGreen)
            } else if model.menu != nil {
                hintRows([("l/↵", "run"), ("j/k", "move"), ("h/esc", "back")])
            } else if model.searching {
                hintRows([("esc", "normal"), ("↑↓", "move"), ("^w", "word"), ("^u", "clear"),
                          ("'", "exact"), ("!", "not"), ("^", "prefix"), ("is:", "image/pinned/url")])
            } else {
                hints
            }
        }
        .font(.system(size: model.metrics.small))
        .lineLimit(1)
        .truncationMode(.tail)
        .frame(maxWidth: .infinity, minHeight: model.metrics.footer, maxHeight: model.metrics.footer, alignment: .leading)
    }

    /// Asking before a delete: the row itself is red, so no need to quote it.
    private var confirmBar: some View {
        HStack(spacing: 8) {
            Image(systemName: "trash")
                .foregroundStyle(Color.danger)
            Text("Delete this clip?")
                .foregroundStyle(Color.keyGlyph)
            Spacer(minLength: 8)
            keycap("y")
            Text("delete").foregroundStyle(Color.metaGray)
            keycap("esc").padding(.leading, 6)
            Text("keep").foregroundStyle(Color.metaGray)
        }
    }

    private func keycap(_ k: String) -> some View {
        Text(k)
            .font(.system(size: model.metrics.meta, weight: .medium).monospaced())
            .foregroundStyle(Color.keyGlyph)
            .padding(.horizontal, 5)
            .padding(.vertical, 1)
            .background(Color.white.opacity(0.12), in: RoundedRectangle(cornerRadius: 4))
    }

    private var hints: some View {
        var pairs = [("↵", "paste"), ("j/k", "move"), ("i", "search"), ("y", "copy"), ("l", "actions"),
                     ("p", "preview"), ("P", "pin"), ("d", "del"), ("esc", "close")]
        for a in model.actions where !a.key.isEmpty { pairs.append((a.key, a.label)) }
        return hintRows(pairs)
    }

    /// Key glyphs bright, what they do gray.
    /// Hints on up to two lines: split where the first holds about half
    /// the text, so both lines read evenly.
    private func hintRows(_ pairs: [(String, String)]) -> some View {
        let lengths = pairs.map { $0.0.count + $0.1.count + 4 }
        let total = lengths.reduce(0, +)
        var split = pairs.count
        if total > 40 {
            var run = 0
            for (i, n) in lengths.enumerated() {
                run += n
                if run * 2 >= total { split = i + 1; break }
            }
        }
        return VStack(alignment: .leading, spacing: 0) {
            hintText(Array(pairs[..<split]))
            if split < pairs.count { hintText(Array(pairs[split...])) }
        }
    }

    private func hintText(_ pairs: [(String, String)]) -> Text {
        var t = Text("")
        for (i, (k, what)) in pairs.enumerated() {
            t = t + Text((i == 0 ? "" : "   ") + k).foregroundColor(.keyGlyph).fontWeight(.medium)
                + Text(" " + what).foregroundColor(.metaGray)
        }
        return t
    }
}

struct Row: View {
    @ObservedObject var model: Model
    let clip: Clip
    let selected: Bool

    var body: some View {
        let m = model.metrics
        HStack(spacing: 10) {
            tile
            VStack(alignment: .leading, spacing: 1) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text(labelText)
                        .lineLimit(1)
                        .truncationMode(.tail)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    Text(Model.age(clip.updated))
                        .font(.system(size: m.small).monospacedDigit())
                        .fontWeight(.regular)
                        .foregroundStyle(selected ? dim : Color.iconGray)
                }
                Text(model.meta(clip))
                    .font(.system(size: m.meta))
                    .fontWeight(.regular)
                    .foregroundStyle(selected ? dim : Color.metaGray)
                    .lineLimit(1)
                    .truncationMode(.tail)
            }
        }
        .padding(.leading, 10)
        .padding(.trailing, 12)
        .frame(height: m.clipRow)
        .foregroundStyle(selected ? (doomed ? Color.white : Color.onBar) : Color.primary)
        .fontWeight(selected ? .semibold : .regular)
        .background(selected ? (doomed ? Color.danger : Color.barGreen) : Color.clear,
                    in: RoundedRectangle(cornerRadius: 10))
    }

    /// Waiting on a delete confirmation for this row.
    private var doomed: Bool { selected && model.confirmingDelete == clip.id }
    /// Secondary text on the selection bar.
    private var dim: Color { doomed ? Color.white.opacity(0.75) : Color.onBarDim }

    /// The label, with what the search matched in green (underlined on
    /// the green selection bar). Long labels are cut before rendering.
    private var labelText: AttributedString {
        let label = String(model.label(clip).prefix(300))
        let hits = model.highlights(clip, label: label)
        guard !hits.isEmpty else { return AttributedString(label) }
        var out = AttributedString()
        var run = "", runHit = false
        func flush() {
            guard !run.isEmpty else { return }
            var a = AttributedString(run)
            if runHit {
                if selected { a.underlineStyle = .single } else { a.foregroundColor = .barGreen }
                a.inlinePresentationIntent = .stronglyEmphasized
            }
            out += a
            run = ""
        }
        for (i, c) in label.enumerated() {
            let hit = hits.contains(i)
            if hit != runHit { flush(); runHit = hit }
            run.append(c)
        }
        flush()
        return out
    }

    /// The kind icon on a rounded tile; pinned clips get a pin badge on
    /// its top-right corner, ringed in the row's color.
    private var tile: some View {
        let m = model.metrics
        return Image(systemName: clip.isImage ? "photo" : "text.alignleft")
            .font(.system(size: m.small, weight: .medium))
            .foregroundStyle(selected ? (doomed ? Color.white : Color.onBar) : (clip.isImage ? Color.imageKind : Color.iconGray))
            .frame(width: m.tile, height: m.tile)
            .background(selected ? (doomed ? Color.white.opacity(0.18) : Color.onBar.opacity(0.12)) : Color.white.opacity(0.07),
                        in: RoundedRectangle(cornerRadius: (m.tile / 4).rounded()))
            .overlay(alignment: .topTrailing) {
                if clip.pinned {
                    Image(systemName: "pin.fill")
                        .font(.system(size: m.tiny - 1))
                        .foregroundStyle(Color.imageKind)
                        .padding(2)
                        .background(Circle().fill(selected ? (doomed ? Color.danger : Color.barGreen) : Color(white: 0.12)))
                        .offset(x: 6, y: -6)
                }
            }
    }
}

struct PreviewView: View {
    @ObservedObject var model: Model

    var body: some View {
        if let c = model.current {
            VStack(alignment: .leading, spacing: 8) {
                Text(meta(c)).font(.system(size: model.metrics.small)).foregroundStyle(.secondary)
                if c.isImage {
                    if let img = NSImage(contentsOfFile: c.image_path) {
                        Image(nsImage: img)
                            .resizable()
                            .scaledToFit()
                            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
                    } else {
                        Text(c.image_path).foregroundStyle(.secondary)
                    }
                } else if c.isMasked {
                    VStack(alignment: .leading, spacing: 6) {
                        Text(c.display ?? "••••••••").font(.system(size: model.metrics.mono, design: .monospaced))
                        Text("Hidden by the \(c.rule ?? "") rule. ↵ and y still use the full text.")
                            .font(.system(size: model.metrics.small)).foregroundStyle(.secondary)
                    }
                } else if c.fetches {
                    fetchedView(c)
                } else if c.isHTML {
                    HTMLView(html: c.text)
                } else {
                    TextPreview(text: c.text, size: model.metrics.mono)
                }
            }
            .onAppear { model.fetchPreview(for: c) }
            .onChange(of: c.id) { model.fetchPreview(for: c) }
        } else {
            Text("Nothing selected").foregroundStyle(.secondary)
        }
    }

    @ViewBuilder
    private func fetchedView(_ c: Clip) -> some View {
        switch model.fetched[c.id] {
        case .done(let out):
            if c.isHTML { HTMLView(html: out) } else { TextPreview(text: out, size: model.metrics.mono) }
        case .failed(let err):
            Text(err).foregroundStyle(.red).font(.system(size: model.metrics.small))
        case .loading, nil:
            HStack(spacing: 6) {
                ProgressView().controlSize(.small)
                Text("fetching preview…").foregroundStyle(.secondary)
            }
        }
    }

    private func meta(_ c: Clip) -> String {
        let f = DateFormatter()
        f.dateFormat = "EEE MMM dd HH:mm"
        var s = "\(c.kind) · copied \(c.copy_count)× · \(f.string(from: c.updated))"
        if c.pinned { s = "pinned · " + s }
        if let r = c.rule, !r.isEmpty { s += " · \(r)" }
        return s
    }
}

struct TextPreview: View {
    let text: String
    let size: CGFloat

    var body: some View {
        ScrollView {
            Text(String(text.prefix(16 * 1024)))
                .font(.system(size: size, design: .monospaced))
                .frame(maxWidth: .infinity, alignment: .leading)
                .textSelection(.enabled)
        }
    }
}

struct MenuView: View {
    @ObservedObject var model: Model
    let entries: [MenuEntry]

    var body: some View {
        VStack(alignment: .leading, spacing: model.metrics.gap) {
            if let c = model.current {
                Text("Actions · \(model.label(c))")
                    .font(.system(size: model.metrics.small)).foregroundStyle(.secondary)
                    .lineLimit(1).truncationMode(.tail)
                    .padding(.horizontal, 6)
                    .frame(height: model.metrics.row)
            }
            ForEach(Array(entries.enumerated()), id: \.offset) { i, entry in
                let selected = i == model.menuSelected
                HStack {
                    Text(entry.title).lineLimit(1)
                    Spacer(minLength: 8)
                    Text(entry.key)
                        .font(.system(size: model.metrics.small, design: .monospaced))
                        .foregroundStyle(selected ? Color.barText.opacity(0.8) : Color.secondary)
                }
                .padding(.horizontal, 6)
                .frame(height: model.metrics.row)
                .foregroundStyle(selected ? Color.barText : Color.primary)
                .fontWeight(selected ? .semibold : .regular)
                .background(selected ? Color.barGreen : Color.clear, in: RoundedRectangle(cornerRadius: 10))
            }
        }
    }
}
