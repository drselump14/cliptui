import Foundation

/// The filter language, fzf-style. Space-separated terms, all of which
/// must match, in any order:
///
///	foo      fuzzy: substring first, else the letters in order
///	'foo     exact substring
///	^foo     starts with
///	foo$     ends with
///	!foo     must not contain
///	is:image is:text is:pinned is:<rule> (url, html, secret, ...)
///
/// Smart case: a term with an uppercase letter matches case-sensitively.
/// Results rank by how well the weakest term matches (prefix > word start
/// > anywhere > tight fuzzy > loose fuzzy), then by history order.
struct SearchQuery {
    enum Kind { case fuzzy, exact, prefix, suffix, exclude }

    struct Term {
        let kind: Kind
        let text: String
        let lowered: String
        let caseSensitive: Bool
    }

    struct Filter {
        let value: String
    }

    let terms: [Term]
    let filters: [Filter]

    var isEmpty: Bool { terms.isEmpty && filters.isEmpty }

    init(_ q: String) {
        var terms: [Term] = [], filters: [Filter] = []
        for raw in q.split(whereSeparator: { $0.isWhitespace }).map(String.init) {
            if raw.lowercased().hasPrefix("is:") {
                let v = String(raw.dropFirst(3)).lowercased()
                if !v.isEmpty { filters.append(Filter(value: v)) }
                continue
            }
            var kind = Kind.fuzzy
            var t = Substring(raw)
            if t.hasPrefix("!") { kind = .exclude; t = t.dropFirst() }
            else if t.hasPrefix("'") { kind = .exact; t = t.dropFirst() }
            else if t.hasPrefix("^") { kind = .prefix; t = t.dropFirst() }
            else if t.count > 1, t.hasSuffix("$") { kind = .suffix; t = t.dropLast() }
            guard !t.isEmpty else { continue }
            let s = String(t)
            terms.append(Term(kind: kind, text: s, lowered: s.lowercased(),
                              caseSensitive: s != s.lowercased()))
        }
        self.terms = terms
        self.filters = filters
    }

    /// One searchable clip: its text both ways, and what is: matches.
    struct Haystack {
        let text: String
        let lowered: String
        let tags: [String] // e.g. ["text", "pinned", "url"]
        // The first fuzzyLimit scalars of each, for fuzzy matching: built
        // once per list load, not per key.
        let scalars: [Unicode.Scalar]
        let loweredScalars: [Unicode.Scalar]
        // Whole text as UTF-8, for substring search with memmem (Foundation's
        // range(of:) is far slower on long clips).
        let bytes: [UInt8]
        let loweredBytes: [UInt8]

        init(text: String, tags: [String]) {
            self.text = text
            self.lowered = text.lowercased()
            self.tags = tags
            self.scalars = Array(text.unicodeScalars.prefix(SearchQuery.fuzzyLimit))
            self.loweredScalars = Array(lowered.unicodeScalars.prefix(SearchQuery.fuzzyLimit))
            self.bytes = Array(text.utf8)
            self.loweredBytes = Array(lowered.utf8)
        }
    }

    /// nil if h doesn't match; else (weakest tier, sum of tiers).
    func rank(_ h: Haystack) -> (Int, Int)? {
        for f in filters where !h.tags.contains(where: { $0.hasPrefix(f.value) }) { return nil }
        var weakest = Int.max, sum = 0
        for t in terms {
            let hay = t.caseSensitive ? h.bytes : h.loweredBytes
            let needle = Array((t.caseSensitive ? t.text : t.lowered).utf8)
            let tier: Int
            switch t.kind {
            case .exclude:
                if Self.find(needle, in: hay) != nil { return nil }
                continue
            case .prefix:
                let start = hay.firstIndex { !Self.isSpace($0) } ?? hay.count
                guard hay[start...].starts(with: needle) else { return nil }
                tier = 4
            case .suffix:
                var end = hay.count
                while end > 0, Self.isSpace(hay[end - 1]) { end -= 1 }
                guard end >= needle.count, hay[(end - needle.count)..<end].elementsEqual(needle) else { return nil }
                tier = 3
            case .exact:
                guard let at = Self.find(needle, in: hay) else { return nil }
                tier = Self.substringTier(hay, at)
            case .fuzzy:
                if let at = Self.find(needle, in: hay) {
                    tier = Self.substringTier(hay, at)
                } else if let span = Self.fuzzySpan(Array((t.caseSensitive ? t.text : t.lowered).unicodeScalars),
                                                    in: t.caseSensitive ? h.scalars : h.loweredScalars) {
                    tier = span <= needle.count * 2 + 2 ? 1 : 0
                } else {
                    return nil
                }
            }
            weakest = min(weakest, tier)
            sum += tier
        }
        return (weakest == .max ? 0 : weakest, sum)
    }

    private static func isSpace(_ b: UInt8) -> Bool { b == 0x20 || (0x09...0x0D).contains(b) }

    /// Byte offset of needle in hay, or nil.
    private static func find(_ needle: [UInt8], in hay: [UInt8]) -> Int? {
        guard !needle.isEmpty, needle.count <= hay.count else { return nil }
        return hay.withUnsafeBytes { h in
            needle.withUnsafeBytes { n in
                guard let p = memmem(h.baseAddress, h.count, n.baseAddress, n.count) else { return nil }
                return h.baseAddress!.distance(to: UnsafeRawPointer(p))
            }
        }
    }

    /// 4 at the start, 3 at a word start, 2 anywhere else.
    private static func substringTier(_ b: [UInt8], _ at: Int) -> Int {
        if b[..<at].allSatisfy(isSpace) { return 4 }
        let prev = b[at - 1]
        // ASCII letters and digits continue a word; so does any non-ASCII byte.
        let wordy = (0x30...0x39).contains(prev) || (0x41...0x5A).contains(prev)
            || (0x61...0x7A).contains(prev) || prev >= 0x80 || prev == 0x5F
        return wordy ? 2 : 3
    }

    /// Fuzzy search looks at most this far into a clip.
    static let fuzzyLimit = 4000

    /// The length of the shortest window holding needle's characters in
    /// order (fzf v1: scan forward to the first full match, then back
    /// from its end), or nil.
    private static func fuzzySpan(_ needle: [Unicode.Scalar], in hay: [Unicode.Scalar]) -> Int? {
        guard let p = fuzzyPositions(needle, in: hay) else { return nil }
        return p.last! - p.first! + 1
    }

    static func fuzzyPositions<C: Equatable>(_ needle: [C], in hay: [C]) -> [Int]? {
        guard !needle.isEmpty else { return nil }
        var j = 0, end = -1
        for (i, c) in hay.enumerated() where c == needle[j] {
            j += 1
            if j == needle.count { end = i; break }
        }
        guard end >= 0 else { return nil }
        var out = [Int](), k = needle.count - 1
        var i = end
        while k >= 0 {
            if hay[i] == needle[k] { out.append(i); k -= 1 }
            i -= 1
        }
        return out.reversed()
    }

    /// Which characters of a row's label to highlight: each positive term's
    /// substring match, else its fuzzy letters.
    func highlights(in label: String) -> Set<Int> {
        let chars = Array(label)
        let lowered = Array(label.lowercased())
        guard chars.count == lowered.count else { return [] } // a case change altered the length
        var out = Set<Int>()
        for t in terms where t.kind != .exclude {
            let hay = t.caseSensitive ? chars : lowered
            let needle = Array(t.caseSensitive ? t.text : t.lowered)
            if let at = Self.indexOf(needle, in: hay, kind: t.kind) {
                out.formUnion(at..<(at + needle.count))
            } else if t.kind == .fuzzy, let p = Self.fuzzyPositions(needle, in: hay) {
                out.formUnion(p)
            }
        }
        return out
    }

    private static func indexOf(_ needle: [Character], in hay: [Character], kind: Kind) -> Int? {
        guard !needle.isEmpty, needle.count <= hay.count else { return nil }
        switch kind {
        case .prefix:
            let start = hay.firstIndex { !$0.isWhitespace } ?? 0
            return hay[start...].starts(with: needle) ? start : nil
        case .suffix:
            var end = hay.count
            while end > 0, hay[end - 1].isWhitespace { end -= 1 }
            guard end >= needle.count else { return nil }
            return Array(hay[(end - needle.count)..<end]) == needle ? end - needle.count : nil
        default:
            for i in 0...(hay.count - needle.count) where hay[i] == needle[0] {
                if Array(hay[i..<(i + needle.count)]) == needle { return i }
            }
            return nil
        }
    }
}
