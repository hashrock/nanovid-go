import AVFoundation
import Foundation
import Speech

// package macav の macOS の実装。Swift 版 nanovid の AudioRecorder と Transcriber を移したもの。

// MARK: - 録音

func makeRecorder() throws -> any Recorder { MicRecorder() }

final class MicRecorder: Recorder {
    func access() async throws -> Bool {
        switch AVCaptureDevice.authorizationStatus(for: .audio) {
        case .authorized: return true
        case .notDetermined: return await AVCaptureDevice.requestAccess(for: .audio)
        default: return false
        }
    }

    func start(path: String, level: @escaping @Sendable (Double) -> Void) throws -> any Recording {
        guard AVCaptureDevice.authorizationStatus(for: .audio) == .authorized else {
            throw MacavError.denied
        }
        return try MicRecording(url: URL(fileURLWithPath: path), level: level)
    }
}

/// 録音中の 1 本。録った WAV はそのまま素材になる（変換もテンポラリも挟まない）。
final class MicRecording: Recording, @unchecked Sendable {
    private let engine = AVAudioEngine()
    private let lock = NSLock()
    private var file: AVAudioFile?
    private var frames: AVAudioFramePosition = 0
    private var shown: Double = 0
    private var seconds: Double?
    private let rate: Double

    init(url: URL, level: @escaping @Sendable (Double) -> Void) throws {
        try FileManager.default.createDirectory(at: url.deletingLastPathComponent(),
                                                withIntermediateDirectories: true)
        let input = engine.inputNode
        let format = input.outputFormat(forBus: 0)
        guard format.sampleRate > 0, format.channelCount > 0 else { throw MacavError.denied }
        rate = format.sampleRate
        let settings: [String: Any] = [
            AVFormatIDKey: kAudioFormatLinearPCM,
            AVSampleRateKey: format.sampleRate,
            AVNumberOfChannelsKey: min(2, format.channelCount),
            AVLinearPCMBitDepthKey: 24,
            AVLinearPCMIsFloatKey: false,
            AVLinearPCMIsBigEndianKey: false,
        ]
        file = try AVAudioFile(forWriting: url, settings: settings)
        input.installTap(onBus: 0, bufferSize: 4096, format: format) { [weak self] buffer, _ in
            guard let self else { return }
            self.lock.lock()
            if let file = self.file {
                try? file.write(from: buffer)
                self.frames += AVAudioFramePosition(buffer.frameLength)
            }
            let peak = Self.peak(buffer)
            // 表示のちらつきを抑えるため、下がるときだけなだらかにする。
            self.shown = peak > self.shown ? peak : self.shown * 0.8 + peak * 0.2
            let value = self.shown
            self.lock.unlock()
            level(value)
        }
        engine.prepare()
        do {
            try engine.start()
        } catch {
            input.removeTap(onBus: 0)
            file = nil
            throw error
        }
    }

    func stop() throws -> Double {
        lock.lock()
        if let seconds {
            lock.unlock()
            return seconds
        }
        lock.unlock()
        if engine.isRunning { engine.stop() }
        engine.inputNode.removeTap(onBus: 0)
        lock.lock()
        defer { lock.unlock() }
        file = nil // 閉じる
        let s = Double(frames) / rate
        seconds = s
        return s
    }

    func close() throws { _ = try stop() }

    private static func peak(_ buffer: AVAudioPCMBuffer) -> Double {
        guard let data = buffer.floatChannelData?[0] else { return 0 }
        let n = Int(buffer.frameLength)
        var peak: Float = 0
        for i in stride(from: 0, to: n, by: 8) { peak = max(peak, abs(data[i])) }
        return Double(min(1, peak))
    }
}

// MARK: - 書き起こし

func makeTranscriber() throws -> any Transcriber {
    guard #available(macOS 26.0, *) else { throw NativeError.unsupported }
    return SpeechTranscriberModule()
}

@available(macOS 26.0, *)
final class SpeechTranscriberModule: Transcriber {
    func locales() async throws -> [String] {
        await SpeechTranscriber.supportedLocales.map { $0.identifier(.bcp47) }
    }

    func modelInstalled(locale: String) async throws -> Bool {
        let t = try await Self.transcriber(locale)
        switch await AssetInventory.status(forModules: [t]) {
        case .installed: return true
        case .unsupported: throw MacavError.unsupportedLocale
        default: return false
        }
    }

    func installModel(locale: String, progress: @escaping @Sendable (Double) -> Void) async throws {
        let t = try await Self.transcriber(locale)
        guard let request = try await AssetInventory.assetInstallationRequest(supporting: [t]) else { return }
        // 取り寄せの進み具合は KVO でしか取れない。
        let watching = request.progress.observe(\.fractionCompleted, options: [.initial, .new]) { p, _ in
            progress(p.fractionCompleted)
        }
        defer { watching.invalidate() }
        try await request.downloadAndInstall()
    }

    func begin(locale: String) async throws -> any Session {
        let t = try await Self.transcriber(locale)
        guard await AssetInventory.status(forModules: [t]) == .installed else { throw MacavError.noModel }
        let format = await SpeechAnalyzer.bestAvailableAudioFormat(compatibleWith: [t])
            ?? AVAudioFormat(standardFormatWithSampleRate: 16000, channels: 1)!
        return try SpeechSession(transcriber: t, format: format)
    }

    private static func transcriber(_ id: String) async throws -> SpeechTranscriber {
        let target = Locale(identifier: id).identifier(.bcp47)
        guard let locale = await SpeechTranscriber.supportedLocales
            .first(where: { $0.identifier(.bcp47) == target }) else {
            throw MacavError.unsupportedLocale
        }
        return SpeechTranscriber(locale: locale, transcriptionOptions: [], reportingOptions: [],
                                 attributeOptions: [.audioTimeRange])
    }
}

/// 1 回の書き起こし。Go から 16kHz モノラルの音を受け取り、認識器の形に直して流す。
/// 音声ファイルは書かない（中間ファイルを作らない方針のまま）。
@available(macOS 26.0, *)
final class SpeechSession: Session, @unchecked Sendable {
    private let analyzer: SpeechAnalyzer
    private let continuation: AsyncStream<AnalyzerInput>.Continuation
    private let analyzing: Task<Void, Error>
    private let collecting: Task<[Word], Error>
    private let input = AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: Double(16000),
                                      channels: 1, interleaved: false)!
    private let format: AVAudioFormat
    private let converter: AVAudioConverter?

    init(transcriber: SpeechTranscriber, format: AVAudioFormat) throws {
        self.format = format
        converter = format == input ? nil : AVAudioConverter(from: input, to: format)
        let analyzer = SpeechAnalyzer(modules: [transcriber])
        self.analyzer = analyzer
        let (stream, continuation) = AsyncStream<AnalyzerInput>.makeStream()
        self.continuation = continuation
        // 認識結果は解析と並行して届くので、先に受け皿を回しておく。
        collecting = Task {
            var words: [Word] = []
            for try await result in transcriber.results {
                words.append(contentsOf: Self.words(in: result.text))
            }
            return words
        }
        analyzing = Task { _ = try await analyzer.analyzeSequence(stream) }
    }

    func feed(samples: [Float], at: Double) throws {
        guard !samples.isEmpty,
              let buffer = AVAudioPCMBuffer(pcmFormat: input, frameCapacity: AVAudioFrameCount(samples.count))
        else { return }
        buffer.frameLength = AVAudioFrameCount(samples.count)
        samples.withUnsafeBufferPointer { src in
            buffer.floatChannelData![0].update(from: src.baseAddress!, count: samples.count)
        }
        var out = buffer
        if let converter {
            let capacity = AVAudioFrameCount(Double(samples.count) * format.sampleRate / 16000) + 64
            guard let converted = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: capacity) else { return }
            var given = false
            var error: NSError?
            converter.convert(to: converted, error: &error) { _, status in
                if given {
                    status.pointee = .noDataNow
                    return nil
                }
                given = true
                status.pointee = .haveData
                return buffer
            }
            if let error { throw error }
            out = converted
        }
        continuation.yield(AnalyzerInput(buffer: out, bufferStartTime: CMTime(seconds: at, preferredTimescale: 16000)))
    }

    func finish() async throws -> [Word] {
        continuation.finish()
        try await analyzing.value
        // 音声を流し終えてからも、まだ認識結果が届く。ここで待つ。
        try await analyzer.finalizeAndFinishThroughEndOfInput()
        return try await collecting.value.sorted { $0.start < $1.start }
    }

    func close() throws {
        continuation.finish()
        analyzing.cancel()
        collecting.cancel()
        let analyzer = self.analyzer
        Task { await analyzer.cancelAndFinishNow() }
    }

    /// 認識結果の各区間を、時刻付きの語として取り出す。
    private static func words(in text: AttributedString) -> [Word] {
        var words: [Word] = []
        for run in text.runs {
            guard let range = run.audioTimeRange else { continue }
            let piece = String(text[run.range].characters)
            guard !piece.isEmpty else { continue }
            words.append(Word(text: piece, start: range.start.seconds, end: range.end.seconds))
        }
        return words
    }
}
