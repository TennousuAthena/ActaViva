#if DEBUG && canImport(ActaVivaSpeech)
import ActaVivaSpeech
import SwiftUI
import UniformTypeIdentifiers

// Explicit diagnostics only. The test WAV and recognition output never enter
// the library or its queue. Memory is sampled once a second and on completion.
struct SpeechTest: View {
    let config: Configuration
    private enum Engine: String, CaseIterable { case system, neural, gpu }
    @State private var engine = Engine.system
    @State private var picker = false
    @State private var work: Task<Void, Never>?
    @State private var text = ""
    @State private var result = ""
    @Environment(\.scenePhase) private var phase
    @Environment(Recorder.self) private var recorder

    var body: some View {
        Form {
            Picker(tr("转写@@标题"), selection: $engine) {
                Text(tr("系统转写")).tag(Engine.system)
                Text(verbatim: "Core ML · CPU + ANE").tag(Engine.neural)
                Text(verbatim: "Core ML · CPU + GPU").tag(Engine.gpu)
            }.disabled(work != nil)
            if work != nil {
                Button(tr("停止")) { work?.cancel() }
            } else {
                Button(tr("选择测试录音")) { picker = true }.disabled(recorder.active)
            }
            if !result.isEmpty { Text(result).font(.time) }
            if !text.isEmpty { Text(text).textSelection(.enabled) }
        }
        .navigationTitle(tr("语音测试"))
        .fileImporter(isPresented: $picker, allowedContentTypes: [.wav]) { selected in
            if let file = try? selected.get() { work = Task { await run(file) } }
        }
        .onChange(of: phase) { if engine == .gpu && phase != .active { work?.cancel() } }
        .onChange(of: recorder.active) { if recorder.active { work?.cancel() } }
        .onDisappear { work?.cancel() }
    }
    private func memory() -> Int {
        var info = task_vm_info_data_t()
        var count = mach_msg_type_number_t(MemoryLayout<task_vm_info_data_t>.size / MemoryLayout<natural_t>.size)
        let code = withUnsafeMutablePointer(to: &info) { p in
            p.withMemoryRebound(to: integer_t.self, capacity: Int(count)) {
                task_info(mach_task_self_, task_flavor_t(TASK_VM_INFO), $0, &count)
            }
        }
        return code == KERN_SUCCESS ? Int(info.phys_footprint / 1_048_576) : 0
    }
    private func run(_ url: URL) async {
        let granted = url.startAccessingSecurityScopedResource()
        defer { if granted { url.stopAccessingSecurityScopedResource() }; work = nil }
        text = ""
        result = tr("正在测试")
        let device = UIDevice.current
        let before = device.isBatteryMonitoringEnabled
        device.isBatteryMonitoringEnabled = true
        defer { device.isBatteryMonitoringEnabled = before }
        let battery = device.batteryLevel
        await OfflineHost.unload()
        let start = ContinuousClock.now
        var peak = memory(), thermal = ProcessInfo.processInfo.thermalState.rawValue
        let sampling = Task {
            while !Task.isCancelled {
                peak = max(peak, memory())
                thermal = max(thermal, ProcessInfo.processInfo.thermalState.rawValue)
                do { try await Task.sleep(for: .seconds(1)) } catch { return }
            }
        }
        defer { sampling.cancel() }
        do {
            let input = try OfflineHost.file(url)
            let duration = Double(input.length) / 16000
            let phrases: [Phrase]
            if engine == .system {
                phrases = try await makeDictation().recognize(path: url.path, locale: config.systemLocale ?? "") { _ in }
            } else {
                let gpu = engine == .gpu
                phrases = try await OfflineHost.transcribe(url: url, language: config.language, progress: { _ in }) { samples, language in
                    guard OfflineHost.storage.ready(.recognition) else { throw NativeError.unsupported }
                    if gpu, await UIApplication.shared.applicationState != .active { throw CancellationError() }
                    return try await LocalEngine.shared.recognize(directory: OfflineHost.storage.directory(.recognition),
                                                                 samples: samples, language: language == "auto" ? nil : language, compareGPU: gpu)
                }.segments
            }
            try Task.checkCancellation()
            let elapsed = start.duration(to: .now).components
            let time = Double(elapsed.seconds) + Double(elapsed.attoseconds) / 1e18
            result = tr("音频 {0} 秒 · 耗时 {1} 秒 · 峰值 {2} MiB · 热状态 {3}", String(format: "%.1f", duration),
                        String(format: "%.1f", time), String(max(memory(), peak)), String(thermal))
            if device.batteryLevel >= 0 && battery >= 0 {
                result += "\n" + tr("电量 {0}% → {1}%", String(Int((battery * 100).rounded())), String(Int((device.batteryLevel * 100).rounded())))
            }
            text = phrases.map(\.text).joined(separator: "\n")
        } catch { result = Task.isCancelled ? tr("已停止") : tr("模型运行出错") }
        await OfflineHost.unload()
    }
}
#endif
