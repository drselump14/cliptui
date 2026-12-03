import AppKit

// cliptui-panel [--toggle | --show]
//
// The first instance stays running in the background (no Dock icon) and
// owns the panel. Running it again with --toggle (bind that to a hotkey)
// tells the running instance to show or hide the panel, then exits.

let bundleID = "com.dr_selump14.cliptui.panel"
let toggleNote = Notification.Name("com.dr_selump14.cliptui.panel.toggle")

let args = Set(CommandLine.arguments.dropFirst())
let others = NSRunningApplication.runningApplications(withBundleIdentifier: bundleID)
    .filter { $0.processIdentifier != getpid() }
if !others.isEmpty {
    if args.contains("--toggle") || args.contains("--show") {
        DistributedNotificationCenter.default().postNotificationName(
            toggleNote, object: nil, userInfo: nil, deliverImmediately: true)
    }
    exit(0)
}

let app = NSApplication.shared
app.setActivationPolicy(.accessory)

MainActor.assumeIsolated {
    let controller = PanelController()
    DistributedNotificationCenter.default().addObserver(
        forName: toggleNote, object: nil, queue: .main
    ) { _ in
        MainActor.assumeIsolated { controller.toggle() }
    }
    if args.contains("--toggle") || args.contains("--show") {
        controller.show()
    }
    // Keep the controller and the terminal UI's preview companion alive
    // for the life of the app.
    objc_setAssociatedObject(app, "controller", controller, .OBJC_ASSOCIATION_RETAIN)
    objc_setAssociatedObject(app, "companion", Companion(), .OBJC_ASSOCIATION_RETAIN)
}

app.run()
