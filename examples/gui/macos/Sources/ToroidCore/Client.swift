/// HTTP + NDJSON client for the Toroid backend.
import Foundation

public enum APIError: LocalizedError {
    case badResponse(Int)
    case decoding(String)

    public var errorDescription: String? {
        switch self {
        case .badResponse(let code): return "Server returned \(code). Is the backend running?"
        case .decoding(let detail): return "Unexpected server data: \(detail)"
        }
    }
}

public actor APIClient {
    public let host: String
    private let session: URLSession

    public init(host: String) {
        self.host = host
        // Ephemeral but with a cookie store: the backend's unlock flow sets a
        // pairing cookie that every /api request must present (401 otherwise).
        let config = URLSessionConfiguration.ephemeral
        config.httpShouldSetCookies = true
        config.waitsForConnectivity = false
        session = URLSession(configuration: config)
    }

    /// Presents the backend's private launch key to obtain the pairing cookie.
    /// Must be called once before any /api request.
    public func unlock(key: String) async throws {
        struct Body: Encodable { var key: String }
        try await sendVoid("POST", "unlock", body: Body(key: key))
    }

    private func url(_ path: String) -> URL {
        URL(string: "http://\(host)/api/\(path)")!
    }

    private func request(_ method: String, _ path: String, body: (any Encodable)? = nil) throws -> URLRequest {
        var req = URLRequest(url: url(path))
        req.httpMethod = method
        if let body {
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
            req.httpBody = try JSONEncoder().encode(body)
        }
        return req
    }

    private func send<T: Decodable>(_ method: String, _ path: String, body: (any Encodable)? = nil, as type: T.Type) async throws -> T {
        let (data, response) = try await session.data(for: request(method, path, body: body))
        guard let http = response as? HTTPURLResponse, (200..<300).contains(http.statusCode) else {
            let code = (response as? HTTPURLResponse)?.statusCode ?? -1
            throw APIError.badResponse(code)
        }
        do {
            return try JSONDecoder().decode(T.self, from: data)
        } catch {
            throw APIError.decoding(String(decoding: data.prefix(120), as: UTF8.self))
        }
    }

    private func sendVoid(_ method: String, _ path: String, body: (any Encodable)? = nil) async throws {
        let (_, response) = try await session.data(for: request(method, path, body: body))
        guard let http = response as? HTTPURLResponse, (200..<300).contains(http.statusCode) else {
            throw APIError.badResponse((response as? HTTPURLResponse)?.statusCode ?? -1)
        }
    }

    // MARK: - Endpoints

    public func workspace() async throws -> Workspace {
        try await send("GET", "workspace", as: Workspace.self)
    }

    public func models() async throws -> [ModelInfo] {
        struct Catalog: Decodable { var data: [ModelInfo] }
        return try await send("GET", "models", as: Catalog.self).data
    }

    public func folders() async throws -> [String] {
        struct Folders: Decodable { var folders: [String] }
        return try await send("GET", "folders", as: Folders.self).folders
    }

    public func chat(_ id: String, live: Bool = false) async throws -> ChatDetail {
        try await send("GET", "chats/\(id)\(live ? "?live" : "")", as: ChatDetail.self)
    }

    public func pin(_ id: String, _ pinned: Bool) async throws {
        struct Body: Encodable { var pinned: Bool }
        try await sendVoid("PUT", "chats/\(id)/pin", body: Body(pinned: pinned))
    }

    public func rename(_ id: String, title: String) async throws {
        struct Body: Encodable { var title: String }
        try await sendVoid("PUT", "chats/\(id)/title", body: Body(title: title))
    }

    public func seen(_ id: String, ready: Int) async throws {
        struct Body: Encodable { var ready: Int }
        try await sendVoid("PUT", "chats/\(id)/seen", body: Body(ready: ready))
    }

    public func deleteAgent(_ id: String) async throws {
        try await sendVoid("DELETE", "agents/\(id)")
    }

    // MARK: - Turns and streaming

    public struct TurnBody: Encodable {
        public var model: String
        public var workspace: String
        public var chat: String?
        public var agent: String
        public var draft: AgentSettings?
        public var text: String
        public var comments: [Comment]?
        public init(model: String, workspace: String, chat: String? = nil, agent: String = "base", draft: AgentSettings? = nil, text: String, comments: [Comment]? = nil) {
            self.model = model; self.workspace = workspace; self.chat = chat
            self.agent = agent; self.draft = draft; self.text = text; self.comments = comments
        }
    }

    /// Starts a turn and consumes its NDJSON stream, delivering each frame to
    /// `onFrame`. Returns when the stream finishes (done/error) or the task is cancelled.
    public func turn(_ body: TurnBody, onFrame: @escaping @Sendable (Frame) -> Void) async throws {
        var req = try request("POST", "turns", body: body)
        req.timeoutInterval = 0 // stream runs as long as the reply takes
        let (bytes, response) = try await session.bytes(for: req)
        guard let http = response as? HTTPURLResponse, (200..<300).contains(http.statusCode) else {
            throw APIError.badResponse((response as? HTTPURLResponse)?.statusCode ?? -1)
        }
        for try await line in bytes.lines {
            guard let frame = Frame.decode(Data(line.utf8)) else { continue }
            onFrame(frame)
            if case .done = frame { return }
            if case .error = frame { return }
        }
    }

    public func saveAgent(name: String, settings: AgentSettings, preview: String = "") async throws -> Agent {
        struct Body: Encodable { var name: String; var settings: AgentSettings; var preview: String }
        return try await send("POST", "agents", body: Body(name: name, settings: settings, preview: preview), as: Agent.self)
    }

    public func stop(_ chat: String, _ run: String) async throws {
        try await sendVoid("DELETE", "chats/\(chat)/stream/\(run)")
    }
}
