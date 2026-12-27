/// Launches and supervises the Go backend binary, then hands its host to the UI.
import Foundation

enum BackendError: LocalizedError {
    case binaryMissing(String)
    case startup(String)
    case notReady

    var errorDescription: String? {
        switch self {
        case .binaryMissing(let path): return "Backend binary not found at \(path). Run `make cli-backend` first."
        case .startup(let detail): return "Backend failed to start: \(detail)"
        case .notReady: return "Backend did not become ready in time."
        }
    }
}

/// Runs the GUI backend as a child process on a free port and exposes its host.
final class BackendProcess: ObservableObject {
    @Published private(set) var host: String?
    @Published private(set) var key: String?
    @Published private(set) var lastError: String?

    private var process: Process?
    private var stdout: Pipe?
    private let queue = DispatchQueue(label: "toroid.backend")

    /// Expected location of the built binary, relative to this executable.
    private static func binaryURL() -> URL {
        let exe = URL(fileURLWithPath: CommandLine.arguments[0])
        return exe.deletingLastPathComponent()
            .appendingPathComponent("toroid-backend")
    }

    func start() async throws -> (host: String, key: String) {
        if let host, let key { return (host, key) }
        let binary = Self.binaryURL()
        guard FileManager.default.fileExists(atPath: binary.path) else {
            throw BackendError.binaryMissing(binary.path)
        }

        let process = Process()
        process.executableURL = binary
        process.arguments = ["-port", "0"]

        let stdout = Pipe()
        process.standardOutput = stdout
        process.standardError = nil

        try process.run()
        self.process = process
        self.stdout = stdout

        // The backend prints `Open Toroid  http://127.0.0.1:<port>/#<key>`.
        // Parse the host from stdout on a background queue and resume once.
        final class Resumed: @unchecked Sendable { var done = false }
        let resumed = Resumed()
        let continuationQueue = queue
        let parsed: (host: String, key: String) = try await withCheckedThrowingContinuation { continuation in
            continuationQueue.async { [weak self] in
                guard let self else { continuation.resume(throwing: BackendError.notReady); return }
                stdout.fileHandleForReading.readabilityHandler = { handle in
                    let data = handle.availableData
                    if data.isEmpty {
                        handle.readabilityHandler = nil
                        continuationQueue.async {
                            guard !resumed.done else { return }
                            resumed.done = true
                            continuation.resume(throwing: BackendError.notReady)
                        }
                        return
                    }
                    let text = String(decoding: data, as: UTF8.self)
                    for line in text.split(separator: "\n") {
                        guard let range = line.range(of: #"http://(\S+?)/(#(\S+))?"#, options: .regularExpression) else { continue }
                        let match = line[range]
                        let found = String(match.dropFirst(7))
                        let (host, key) = (found.upTo("/"), found.after("#"))
                        handle.readabilityHandler = nil
                        continuationQueue.async {
                            guard !resumed.done else { return }
                            resumed.done = true
                            continuation.resume(returning: (host: host, key: key))
                        }
                        return
                    }
                }
            }
        }
        self.host = parsed.host
        self.key = parsed.key
        return parsed
    }

    func stop() {
        queue.sync {
            stdout?.fileHandleForReading.readabilityHandler = nil
            if let process, process.isRunning {
                process.terminate()
            }
            process = nil
            stdout = nil
        }
        host = nil
        key = nil
    }

    deinit {
        if let process, process.isRunning { process.terminate() }
    }
}

private extension String {
    /// Part before the first occurrence of `marker`, or the whole string.
    func upTo(_ marker: String) -> String {
        guard let idx = range(of: marker)?.lowerBound else { return self }
        return String(self[..<idx])
    }

    /// Part after the first occurrence of `marker`, or an empty string.
    func after(_ marker: String) -> String {
        guard let idx = range(of: marker)?.upperBound else { return "" }
        return String(self[idx...])
    }
}
