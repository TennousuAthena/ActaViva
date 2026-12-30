import JavaScriptCore
import SwiftUI

// The same bundled DiceBear renderer and due dates as the desktop and ArkUI.
// Data is passed as arguments only. No web view, network or user scripts.
@MainActor final class Illustrations {
    static let shared = Illustrations()
    private let context = JSContext()
    private var cache: [[String]: Artwork] = [:]
    private init() {
        if let data = NSDataAsset(name: "Portrait")?.data {
            context?.evaluateScript(String(decoding: data, as: UTF8.self))
        }
    }

    struct Artwork {
        let background: Color
        let letter: String
        let layers: [String]
        let image: UIImage?
    }

    func face(_ name: String, me: Bool, avatar: String, directory: URL?) -> Artwork {
        let key = [name, String(me), avatar, directory?.path ?? ""]
        if let artwork = cache[key] { return artwork }
        let value = context?.objectForKeyedSubscript("face")?.call(withArguments: [name, me, avatar])?.toDictionary()
        let color = value?["color"] as? String ?? ""
        let letter = value?["letter"] as? String ?? ""
        let layers = value?["layers"] as? [String] ?? []
        var image: UIImage?
        if let directory, let photo = value?["photo"] as? String, photo.wholeMatch(of: /[a-zA-Z0-9_-]+\.jpg/) != nil {
            image = UIImage(contentsOfFile: directory.appending(path: "avatars").appending(path: photo).path)?.preparingThumbnail(of: CGSize(width: 160, height: 160))
        }
        let result = Artwork(background: Color(uiColor: UIColor(hex: UInt32(color.dropFirst(), radix: 16) ?? 0xE3E5E8)),
                             letter: letter.isEmpty && layers.isEmpty && image == nil ? String(name.prefix(1)) : letter,
                             layers: layers, image: image)
        if cache.count >= 160 { cache.removeAll() }
        cache[key] = result
        return result
    }

    func deadline(_ due: String) -> String {
        let language = Bundle.main.preferredLocalizations.first ?? "en"
        return context?.objectForKeyedSubscript("due")?.call(withArguments: [due, language])?.toString() ?? due
    }
}

struct Face: View {
    @Environment(LibraryStore.self) private var store
    let name: String
    let owner: String
    let size: CGFloat
    var body: some View {
        let person = store.shelf?.people.first { $0.name == name }
        let face = Illustrations.shared.face(name, me: person?.me ?? (name == owner), avatar: person?.avatar ?? "", directory: store.directory)
        ZStack {
            face.background
            if let image = face.image { Image(uiImage: image).resizable().scaledToFill() }
            else if !face.letter.isEmpty { Text(face.letter).font(.system(size: size * 0.42, weight: .medium)).foregroundStyle(Color(uiColor: UIColor(hex: 0x364050))) }
            else {
                ForEach(face.layers, id: \.self) { part in Image(part).renderingMode(.original).resizable() }
            }
        }.frame(width: size, height: size).clipShape(Circle()).accessibilityHidden(true)
    }
}
