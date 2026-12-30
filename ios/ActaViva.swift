import SwiftUI
import ActaVivaSpeech

@main
struct ActaViva: App {
    var body: some Scene {
        WindowGroup {
            LibraryView(home: URL.applicationSupportDirectory.appending(path: "ActaViva"), store: LibraryStore(offline: true))
        }
    }
}
