import Foundation
import SwiftUI
import TinyASRVerifyCore

@main
struct VerifyApp: App {
    var body: some Scene {
        WindowGroup {
            Text("TinyASR Verify").task {
                let res = Bundle.main.resourceURL!
                let packs = res.appending(path: "packs").path
                let zh = res.appending(path: "audio/zh_normal.wav").path
                let ja = res.appending(path: "audio/ja_normal.wav").path
                let text: String? = packs.withCString { p in
                    zh.withCString { z in
                        ja.withCString { j in
                            guard let ptr = VerifyTinyASR(
                                UnsafeMutablePointer(mutating: p),
                                UnsafeMutablePointer(mutating: z),
                                UnsafeMutablePointer(mutating: j)
                            ) else { return nil }
                            defer { VerifyTinyASRFree(ptr) }
                            return String(cString: ptr)
                        }
                    }
                }
                if let text {
                    for line in text.split(separator: "\n", omittingEmptySubsequences: false) {
                        print("TINYASR_VERIFY " + line)
                    }
                } else {
                    print("TINYASR_VERIFY {\"error\":\"null response\"}")
                }
                fflush(stdout)
                exit(0)
            }
        }
    }
}
