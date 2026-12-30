// Run once per version so neither Bundle nor Launch Services results are cached
// in the test process across replacement. Never request Automation or TCC access.
import AppKit

let env = ProcessInfo.processInfo.environment
guard env["GITHUB_ACTIONS"] == "true", env["UPGRADE_RUNNER"] == "github-hosted",
      env["RUNNER_OS"] == "macOS", CommandLine.arguments.count == 3 else { exit(2) }
let target = URL(fileURLWithPath: CommandLine.arguments[1]).resolvingSymlinksInPath()
let id = CommandLine.arguments[2]
let workspace = NSWorkspace.shared
let config = NSWorkspace.OpenConfiguration()
config.environment = ["ACTAVIVA_HOME": env["ACTAVIVA_HOME"]!, "ACTAVIVA_VOICEPRINTS": env["ACTAVIVA_VOICEPRINTS"]!, "MYGO_LOCALE": "en"]

func fail(_ message: String) -> Never {
    print(message)
    exit(1)
}

func waitFor(_ description: String, _ condition: () -> Bool) {
    let deadline = Date().addingTimeInterval(60)
    while !condition() {
        if Date() >= deadline { fail("Timed out waiting for " + description) }
        RunLoop.current.run(until: Date().addingTimeInterval(0.2))
    }
}

func hasWindow(_ pid: pid_t) -> Bool {
    // Inspect only owner and layer. No screen capture or window titles.
    guard let windows = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]] else { return false }
    return windows.contains { $0[kCGWindowOwnerPID as String] as? pid_t == pid && $0[kCGWindowLayer as String] as? Int == 0 }
}

var launched: NSRunningApplication?
workspace.openApplication(at: target, configuration: config) { app, _ in
    guard let app else { fail("Launch Services failed to open the application") }
    launched = app
}
waitFor("launch") { launched != nil }
let app = launched!
guard app.bundleURL?.resolvingSymlinksInPath().path == target.path, app.bundleIdentifier == id else {
    fail("Running bundle path or identifier mismatch")
}
waitFor("window and library") {
    if app.isTerminated { fail("Application quit before opening") }
    return app.isFinishedLaunching && hasWindow(app.processIdentifier) &&
        FileManager.default.fileExists(atPath: env["ACTAVIVA_HOME"]! + "/.pipeline.lock")
}
print("Verified running bundle, window and library")
if id == "moe.kiwi.actaviva" {
    let log = FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Library/Logs/ActaViva/actaviva.log")
    let rendered = "window: page rendered pid=\(app.processIdentifier)\n"
    waitFor("rendered page") {
        if app.isTerminated { fail("Application quit before rendering") }
        return (try? String(contentsOf: log, encoding: .utf8))?.contains(rendered) == true
    }
    print("Verified rendered page")
}
for scheme in ["actaviva", "jide"] {
    let url = URL(string: scheme + "://r/upgrade-probe")!
    waitFor(scheme + " handler") {
        guard let handler = workspace.urlForApplication(toOpen: url) else { return false }
        return handler.resolvingSymlinksInPath().path == target.path && Bundle(url: handler)?.bundleIdentifier == id
    }
    print("Verified " + scheme + " handler")
}
let copies = ["dev.actaviva.app", "moe.kiwi.actaviva"].flatMap { workspace.urlsForApplications(withBundleIdentifier: $0) }
let installed = copies.filter { FileManager.default.fileExists(atPath: $0.path) }.map { $0.resolvingSymlinksInPath().path }
guard Set(installed) == [target.path] else { fail("Unexpected installed application count or path") }
guard app.terminate() else { fail("Quit request refused") }
waitFor("normal quit") { app.isTerminated }
print("Application quit")
