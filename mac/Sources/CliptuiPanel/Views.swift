import SwiftUI

// Colors: a yellow accent (selection bar, search outline, matches), muted
// gray secondary text, blue text marker, yellow image marker and pin.
extension Color {
    static let accent = Color(red: 0xEB / 255, green: 0xCB / 255, blue: 0x6B / 255)
    static let barText = Color(red: 0x39 / 255, green: 0x39 / 255, blue: 0x39 / 255)
    static let textKind = Color(red: 0x7A / 255, green: 0xA2 / 255, blue: 0xF7 / 255)
    static let imageKind = Color(red: 0xFF / 255, green: 0xD0 / 255, blue: 0x80 / 255)
    // Two-line rows (design C2): dark text and brown secondary text on the
    // yellow bar, gray icons and meta elsewhere.
    static let onBar = Color(red: 0x2A / 255, green: 0x2A / 255, blue: 0x2A / 255)
    static let onBarDim = Color(red: 0x5A / 255, green: 0x48 / 255, blue: 0x1E / 255)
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
                .strokeBorder(model.searching ? Color.accent.opacity(0.8) : Color.white.opacity(0.1),
                              lineWidth: model.searching ? 1.5 : 1)
        )
    }

    /// The query; while typing, a cursor bar at its end.
    private var fieldText: AttributedString {
        var out = AttributedString(model.query)
        if model.searching {
            var bar = AttributedString("▏")
            bar.foregroundColor = .accent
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
            if model.confirmingClear {
                clearPrompt
            } else if let s = model.status {
                Text(s).foregroundStyle(model.statusIsError ? Color.red : Color.accent)
            } else if model.menu != nil {
                hintRows([("l/↵", "run"), ("j/k", "move"), ("h/esc", "back")])
            } else if model.searching {
                hintRows(searchHints)
            } else {
                hints
            }
        }
        .font(.system(size: model.metrics.small))
        .lineLimit(1)
        .truncationMode(.tail)
        .frame(maxWidth: .infinity, minHeight: model.metrics.footer, maxHeight: model.metrics.footer, alignment: .leading)
    }

    /// C waiting for a span: a red-tinted bar of keycaps, a note under it.
    private var clearPrompt: some View {
        let spans = Model.clearSpans.enumerated().map { ("\($0.offset + 1)", $0.element) }
        return VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 10) {
                HStack(spacing: 5) {
                    Image(systemName: "trash.fill")
                    Text("Clear last").fontWeight(.semibold)
                }
                .foregroundStyle(Color.danger)
                ForEach(spans, id: \.0) { k, span in
                    HStack(spacing: 4) {
                        clearKey(k)
                        Text(span).foregroundStyle(Color.primary)
                    }
                }
                Spacer(minLength: 0)
            }
            Text("Pinned clips stay · any other key cancels")
                .foregroundStyle(Color.metaGray)
        }
    }

    private func clearKey(_ k: String) -> some View {
        Text(k)
            .font(.system(size: model.metrics.small - 1, weight: .semibold).monospaced())
            .foregroundStyle(Color.white)
            .padding(.horizontal, 4)
            .frame(minWidth: model.metrics.small + 4)
            .background(Color.danger.opacity(0.55), in: RoundedRectangle(cornerRadius: 4))
    }

    private var hints: some View {
        let k = model.keys
        let pairs = [(k.label("paste"), "paste"), (k.labels("down", "up"), "move"), (k.label("search"), "search"),
                     (k.label("copy"), "copy"), (k.label("menu"), "actions"), (k.label("preview"), "preview"),
                     (k.label("pin"), "pin"), (k.label("delete"), "del"), (k.labels("filter_text", "filter_image"), "text/img"),
                     (k.label("clear"), "clear"), (k.label("quit"), "close")]
        return hintRows(pairs.filter { !$0.0.isEmpty })
    }

    /// While typing a filter: its insert-mode keys (the ones that don't
    /// type text), the line editing keys, and the search syntax.
    private var searchHints: [(String, String)] {
        let k = model.keys
        let pairs = [(k.insertLabel("normal"), "normal"), ("↑↓", "move"), ("^w", "word"), ("^u", "clear"),
                     (k.insertLabel("preview"), "preview"), (k.insertLabel("menu"), "actions"),
                     ("'", "exact"), ("!", "not"), ("^", "prefix"), ("is:", "kind")]
        return pairs.filter { !$0.0.isEmpty }
    }

    /// Hints as a grid of keycaps: two rows, columns lined up and spread
    /// across the footer.
    private func hintRows(_ pairs: [(String, String)]) -> some View {
        let perRow = pairs.count > 5 ? (pairs.count + 1) / 2 : pairs.count
        let rows = stride(from: 0, to: pairs.count, by: perRow).map { Array(pairs[$0..<min($0 + perRow, pairs.count)]) }
        return Grid(alignment: .leading, horizontalSpacing: 0, verticalSpacing: 4) {
            ForEach(rows.indices, id: \.self) { r in
                GridRow {
                    ForEach(0..<perRow, id: \.self) { c in
                        if c < rows[r].count {
                            hint(rows[r][c].0, rows[r][c].1)
                                .frame(maxWidth: .infinity, alignment: .leading)
                        } else {
                            Color.clear.gridCellUnsizedAxes([.horizontal, .vertical])
                        }
                    }
                }
            }
        }
    }

    private func hint(_ key: String, _ what: String) -> some View {
        HStack(spacing: 5) {
            Text(key)
                .font(.system(size: model.metrics.small - 1, weight: .medium).monospaced())
                .foregroundStyle(Color.keyGlyph)
                .padding(.horizontal, 4)
                .frame(minWidth: model.metrics.small + 4)
                .background(Color.white.opacity(0.10), in: RoundedRectangle(cornerRadius: 4))
            Text(what).foregroundStyle(Color.metaGray)
        }
        .lineLimit(1)
    }
}

struct Row: View {
    @ObservedObject var model: Model
    let clip: Clip
    let selected: Bool

    var body: some View {
        let m = model.metrics
        content
            .blur(radius: doomed ? 5 : 0)
            .opacity(doomed ? 0.55 : 1)
            .overlay { if doomed { confirm } }
            .frame(height: m.clipRow)
            .background(selected ? (doomed ? Color.danger : Color.accent) : Color.clear,
                        in: RoundedRectangle(cornerRadius: 10))
            .clipShape(RoundedRectangle(cornerRadius: 10))
    }

    private var content: some View {
        let m = model.metrics
        return HStack(spacing: 10) {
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
        .frame(maxHeight: .infinity)
        .foregroundStyle(selected ? (doomed ? Color.white : Color.onBar) : Color.primary)
        .fontWeight(selected ? .semibold : .regular)
    }

    /// Asking before a delete, over the row it would delete.
    private var confirm: some View {
        let m = model.metrics
        return HStack(spacing: 8) {
            Image(systemName: "trash.fill")
            Text("Delete this clip?").fontWeight(.semibold)
            Spacer(minLength: 8)
            keycap("y")
            Text("delete").foregroundStyle(Color.white.opacity(0.8))
            keycap("esc").padding(.leading, 6)
            Text("keep").foregroundStyle(Color.white.opacity(0.8))
        }
        .font(.system(size: m.small + 1))
        .foregroundStyle(Color.white)
        .padding(.horizontal, 16)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(Color.black.opacity(0.18))
    }

    private func keycap(_ k: String) -> some View {
        Text(k)
            .font(.system(size: model.metrics.small, weight: .semibold).monospaced())
            .foregroundStyle(Color.white)
            .padding(.horizontal, 6)
            .padding(.vertical, 2)
            .background(Color.white.opacity(0.22), in: RoundedRectangle(cornerRadius: 4))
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
                if selected { a.underlineStyle = .single } else { a.foregroundColor = .accent }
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
                        // On the yellow bar a yellow pin would vanish.
                        .foregroundStyle(selected && !doomed ? Color.onBar : Color.imageKind)
                        .padding(2)
                        .background(Circle().fill(selected ? (doomed ? Color.danger : Color.accent) : Color(white: 0.12)))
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
                    if let img = Thumbnails.image(c.image_path) {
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
                    Text(entry.key(model.keys))
                        .font(.system(size: model.metrics.small, design: .monospaced))
                        .foregroundStyle(selected ? Color.barText.opacity(0.8) : Color.secondary)
                }
                .padding(.horizontal, 6)
                .frame(height: model.metrics.row)
                .foregroundStyle(selected ? Color.barText : Color.primary)
                .fontWeight(selected ? .semibold : .regular)
                .background(selected ? Color.accent : Color.clear, in: RoundedRectangle(cornerRadius: 10))
            }
        }
    }
}
