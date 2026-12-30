import SwiftUI

/// Use the recording clock, not the live line numbers, after edits and splits.
struct RecordingMap: View {
    let topics: [MapBranch]
    let position: Double
    let jump: (Double) -> Void
    @State private var zoom: CGFloat = 1
    @GestureState private var pinch: CGFloat = 1
    @State private var height: CGFloat = 1
    @Environment(\.dynamicTypeSize) private var size
    private var scale: CGFloat { min(3, max(0.75, zoom * pinch)) }

    var body: some View {
        GeometryReader { proxy in
            let width = max(1, proxy.size.width - 48)
            let bilateral = proxy.size.width >= 840 && !size.isAccessibilitySize
            let active = topics.lastIndex { ($0.points.first?.start ?? 0) <= position }
            ScrollView([.horizontal, .vertical]) {
                VStack(alignment: .leading, spacing: 12) {
                    TopicOutline(topics: topics, active: active, bilateral: bilateral) { jump($0.start) }
                }
                .frame(width: width).fixedSize(horizontal: false, vertical: true)
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
                .scaleEffect(scale, anchor: .topLeading)
                .frame(width: width * scale, height: height * scale, alignment: .topLeading)
                .padding(.horizontal, 24).padding(.bottom, 36)
            }
            .defaultScrollAnchor(.top, for: .alignment)
            .simultaneousGesture(MagnifyGesture().updating($pinch) { value, state, _ in state = value.magnification }
                .onEnded { zoom = min(3, max(0.75, zoom * $0.magnification)) })
            .safeAreaInset(edge: .top, spacing: 0) {
                HStack {
                    Button { zoom = max(0.75, zoom - 0.25) } label: { Label(tr("缩小"), image: "Minus").labelStyle(.iconOnly) }
                        .disabled(zoom <= 0.75)
                    Button(Double(scale).formatted(.percent.precision(.fractionLength(0)))) { zoom = 1 }.monospacedDigit()
                    Button { zoom = min(3, zoom + 0.25) } label: { Label(tr("放大"), image: "Add").labelStyle(.iconOnly) }
                        .disabled(zoom >= 3)
                }.buttonStyle(.bordered).dynamicTypeSize(...DynamicTypeSize.xxLarge)
                    .frame(maxWidth: .infinity).padding(.bottom, 8).background(Color.page)
            }
        }
    }
}
