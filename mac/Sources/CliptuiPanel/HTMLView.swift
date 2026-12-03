import SwiftUI
import WebKit

/// Renders a clip's HTML (or a rule's fetched HTML) as a page. Clip
/// content isn't trusted, so JavaScript is off and every network load
/// (images, stylesheets, fonts, tracking pixels) is blocked: what shows
/// is the markup itself plus its inline styles.
struct HTMLView: NSViewRepresentable {
    let html: String

    /// A content blocker that refuses every load, compiled once.
    @MainActor static var blocker: WKContentRuleList?
    @MainActor static func compileBlocker() {
        let rules = #"[{"trigger":{"url-filter":".*"},"action":{"type":"block"}}]"#
        WKContentRuleListStore.default().compileContentRuleList(
            forIdentifier: "cliptui-block-all", encodedContentRuleList: rules
        ) { list, _ in
            MainActor.assumeIsolated {
                blocker = list
                // Start WebKit's web content process now, off screen, so the
                // first HTML preview doesn't open on a blank frame.
                let cfg = WKWebViewConfiguration()
                cfg.defaultWebpagePreferences.allowsContentJavaScript = false
                cfg.websiteDataStore = .nonPersistent()
                warm = WKWebView(frame: .zero, configuration: cfg)
                warm?.loadHTMLString("", baseURL: nil)
            }
        }
    }
    @MainActor private static var warm: WKWebView?

    final class Coordinator: NSObject, WKNavigationDelegate {
        var loaded: String?
        var blocking = false

        /// Links clicked in the preview don't navigate it.
        func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
                     decisionHandler: @escaping @MainActor (WKNavigationActionPolicy) -> Void) {
            decisionHandler(action.navigationType == .other ? .allow : .cancel)
        }
    }

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeNSView(context: Context) -> WKWebView {
        let cfg = WKWebViewConfiguration()
        cfg.defaultWebpagePreferences.allowsContentJavaScript = false
        cfg.websiteDataStore = .nonPersistent()
        if let b = Self.blocker {
            cfg.userContentController.add(b)
            context.coordinator.blocking = true
        }
        let wv = WKWebView(frame: .zero, configuration: cfg)
        wv.navigationDelegate = context.coordinator
        return wv
    }

    func updateNSView(_ wv: WKWebView, context: Context) {
        guard context.coordinator.loaded != html else { return }
        context.coordinator.loaded = html
        // The blocker covers subresources; without it (still compiling, or
        // failed) render nothing rather than let the page reach the network.
        guard let b = Self.blocker else {
            wv.loadHTMLString("<p style='font:13px system-ui;color:gray'>preparing preview…</p>", baseURL: nil)
            context.coordinator.loaded = nil
            return
        }
        if !context.coordinator.blocking {
            wv.configuration.userContentController.add(b)
            context.coordinator.blocking = true
        }
        wv.loadHTMLString(String(html.prefix(2 << 20)), baseURL: nil)
    }
}
