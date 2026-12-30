import Foundation

// The iOS target compiles the same offline Apple recognizer as desktop Media.
// It never requests installation or authorization in a background operation.
public protocol Dictation: AnyObject {
    func status(locale: String, prepare: Bool) async throws -> String
    func recognize(path: String, locale: String, progress: @escaping @Sendable (Double) throws -> Void) async throws -> [Phrase]
    func listen(locale: String) async throws -> any DictationStream
}

public protocol DictationStream: AnyObject {
    func feed(pcm: Data) async throws -> [Phrase]
    func finish() async throws -> [Phrase]
    func close()
}

enum NativeError: Error { case unsupported }

public struct Phrase: Sendable, Encodable {
    let start, end: Double
    let text: String
    let final: Bool
}
