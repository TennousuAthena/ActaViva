// Runs the shared library in a real app. `ios/Tests/Load/run.sh` installs it on
// a simulator twice, to see that what the first run wrote is still there.
import Foundation
import SwiftUI

struct Folder: Decodable, Sendable { let path: String }
struct Shelf: Decodable, Sendable { let folders: [Folder] }
struct Args: Encodable, Sendable {
    var value: String?
    var llm: Service?
}
struct Service: Codable, Sendable {
    var provider = "custom"
    var url = "https://one.invalid/v1"
    var model = "demo"
    var key: String?
    var consent: String?
}
struct Notice: Decodable, Sendable { let scope: String }
struct Config: Decodable, Sendable { struct Item: Decodable, Sendable { let saved: Bool }; let llm: Item }


/// A file stands in for the keychain. The key in it is made up.
actor Kept {
    private let file = URL.cachesDirectory.appending(path: "load-secrets.json")
    private(set) var saves = 0
    func save(_ args: Data) throws {
        struct Ask: Decodable { struct Args: Decodable { let secrets: [String: String] }; let args: Args }
        try JSONEncoder().encode(JSONDecoder().decode(Ask.self, from: args).args.secrets).write(to: file)
        saves += 1
    }
    func load() -> [String: String] { (try? JSONDecoder().decode([String: String].self, from: Data(contentsOf: file))) ?? [:] }
}

func say(_ line: String) { print("ActaViva LOAD " + line); fflush(stdout) }

func check() async throws {
    let library = Library.shared, kept = Kept()
    let support = URL.applicationSupportDirectory.appending(path: "ActaViva-load")
    try await library.open(.init(home: support.path, temp: URL.temporaryDirectory.path, locale: "zh-Hans", offers: ["secrets"], secrets: await kept.load()),
                           host: { name, args, _ in
                               guard name == "secrets.save" else { throw Library.Failure(message: "unsupported") }
                               try await kept.save(args)
                               return true
                           })
    let before: Shelf = try await library.call("open", Args())
    say("PASS open in the app process, folders kept: \(before.folders.count)")
    let started = Date()
    let answered = try await withThrowingTaskGroup(of: Int.self) { group in
        for _ in 0..<400 { group.addTask { let _: Shelf = try await library.call("open", Args()); return 1 } }
        return try await group.reduce(0, +)
    }
    say("\(answered == 400 ? "PASS" : "FAIL") 400 overlapping calls, ms \(Int(Date().timeIntervalSince(started) * 1000))")
    let _: String = try await library.call("newFolder", Args(value: "手机 \(UUID().uuidString.prefix(6))"))
    let after: Shelf = try await library.call("open", Args())
    say("\(after.folders.count == before.folders.count + 1 ? "PASS" : "FAIL") write and read back")
    var service = Service(key: "fixture-value")
    let notice: Notice = try await library.call("modelNotice", Args(value: "llm", llm: service))
    service.consent = notice.scope
    let config: Config = try await library.call("llmSave", Args(llm: service))
    let file = try String(contentsOf: support.appending(path: "settings.json"), encoding: .utf8)
    let asked = await kept.saves
    say("\(config.llm.saved && asked == 1 && !file.contains("fixture-value") ? "PASS" : "FAIL") key given to the app, not the file")
    // The phone client does not contact a desktop update server.
    let stopped = Task { let _: Shelf = try await library.call("open", Args()) }
    stopped.cancel()
    if case .failure = await stopped.result { say("PASS cancelled call") } else { say("FAIL cancelled call") }
    await library.close()
    say("DONE")
}

@main
struct LoadApp: App {
    var body: some Scene {
        WindowGroup {
            Text("ActaViva").task {
                do { try await check() } catch { say("FAIL \(error.localizedDescription)") }
                exit(0)
            }
        }
    }
}
