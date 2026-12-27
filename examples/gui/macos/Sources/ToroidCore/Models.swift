/// Types mirroring the backend's JSON API (examples/gui/backend).
import Foundation

public struct Chat: Codable, Identifiable, Equatable {
    public let id: String
    public let title: String
    public var pinned: Bool
    public var updated: Int64
    public var agent: String
    public var workspace: String
    public var ready: Int
    public var seen: Int?
    public var stream: String?
    public init(id: String, title: String, pinned: Bool, updated: Int64, agent: String, workspace: String, ready: Int, seen: Int?, stream: String?) {
        self.id = id; self.title = title; self.pinned = pinned; self.updated = updated
        self.agent = agent; self.workspace = workspace; self.ready = ready; self.seen = seen; self.stream = stream
    }
}

public struct AgentSettings: Codable, Equatable {
    public var model: String
    public var thinking: String
    public var system: String
    public var computer: Bool
    public var skills: Bool
    public var delegate: Bool
    public init(model: String, thinking: String, system: String, computer: Bool, skills: Bool, delegate: Bool) {
        self.model = model; self.thinking = thinking; self.system = system
        self.computer = computer; self.skills = skills; self.delegate = delegate
    }
}

public struct Agent: Codable, Identifiable, Equatable {
    public let id: String
    public let name: String
    public var settings: AgentSettings
    public init(id: String, name: String, settings: AgentSettings) {
        self.id = id; self.name = name; self.settings = settings
    }
}

public struct Workspace: Codable, Equatable {
    public var chats: [Chat]
    public var agents: [Agent]
    public var cwd: String
}


public struct ChatDetail: Codable, Equatable {
    public var ready: Int
    public var stream: String
    public var messages: [Message]
    public var agent: String
    public var draft: AgentSettings?
    public var options: ChatOptions
    public var usage: Usage
    public init(ready: Int = 0, stream: String = "", messages: [Message] = [], agent: String = "base", draft: AgentSettings? = nil, options: ChatOptions = ChatOptions(workspace: "", cwd: "", model: ""), usage: Usage = Usage(spendUSD: nil, estimatedSpend: false, used: nil, window: 0, model: nil)) {
        self.ready = ready; self.stream = stream; self.messages = messages; self.agent = agent
        self.draft = draft; self.options = options; self.usage = usage
    }
}

public struct ChatOptions: Codable, Equatable {
    public var workspace: String
    public var cwd: String
    public var model: String
    public init(workspace: String = "", cwd: String = "", model: String = "") {
        self.workspace = workspace; self.cwd = cwd; self.model = model
    }
}

public struct Usage: Codable, Equatable {
    public var spendUSD: Double?
    public var estimatedSpend: Bool
    public var used: Int?
    public var window: Int
    public var model: String?
    public init(spendUSD: Double? = nil, estimatedSpend: Bool = false, used: Int? = nil, window: Int = 0, model: String? = nil) {
        self.spendUSD = spendUSD; self.estimatedSpend = estimatedSpend; self.used = used
        self.window = window; self.model = model
    }
}

public struct Comment: Codable, Equatable {
    public var id: String?
    public var anchor: CommentAnchor?
    public var quote: String
    public var note: String
    public init(id: String? = nil, anchor: CommentAnchor? = nil, quote: String, note: String) {
        self.id = id; self.anchor = anchor; self.quote = quote; self.note = note
    }
}

public struct CommentAnchor: Codable, Equatable {
    public var kind: String
    public var index: Int
    public var start: Int
}

public struct ToolCall: Codable, Equatable, Identifiable {
    public var id: String
    public var name: String
    public var arguments: String
    public var output: String?
    public var failed: Bool?
    public init(id: String, name: String, arguments: String, output: String? = nil, failed: Bool? = nil) {
        self.id = id; self.name = name; self.arguments = arguments; self.output = output; self.failed = failed
    }
}

public struct Message: Codable, Equatable, Identifiable {
    public var role: String
    public var text: String?
    public var call: ToolCall?
    public var comments: [Comment]?
    public var timestamp: Int64?
    public var point: String?
    public var id: String { point ?? "\(role)-\(timestamp ?? 0)-\(call?.id ?? "")" }

    public enum CodingKeys: String, CodingKey { case role, text, call, comments, timestamp, point }

    public init(role: String, text: String? = nil, call: ToolCall? = nil, comments: [Comment]? = nil, timestamp: Int64? = nil, point: String? = nil) {
        self.role = role; self.text = text; self.call = call; self.comments = comments
        self.timestamp = timestamp; self.point = point
    }
}

public struct ModelInfo: Codable, Identifiable, Equatable {
    public var id: String
    public var name: String?
    public var images: Bool?
    public var contextLength: Int?

    public enum CodingKeys: String, CodingKey {
        case id, name, images
        case contextLength = "contextLength"
    }
    public init(id: String, name: String?, images: Bool? = nil, contextLength: Int? = nil) {
        self.id = id; self.name = name; self.images = images; self.contextLength = contextLength
    }
}

// NDJSON stream frames produced by the backend's `generate` (turn.go).
public enum Frame {
    case accepted(timestamp: Int64, text: String)
    case delta(timestamp: Int64, text: String)
    case tool(timestamp: Int64, call: ToolCall)
    case toolResult(id: String, output: String, failed: Bool)
    case usage(Usage)
    case done(ready: Int)
    case error(text: String)

    struct Envelope: Codable {
        var type: String
        var timestamp: Int64?
        var text: String?
        var turn: String?
        var call: ToolCall?
        var id: String?
        var output: String?
        var failed: Bool?
        var usage: Usage?
        var ready: Int?
        var chat: String?
        var comments: [Comment]?
    }

    public static func decode(_ data: Data) -> Frame? {
        guard let env = try? JSONDecoder().decode(Envelope.self, from: data) else { return nil }
        switch env.type {
        case "accepted": return .accepted(timestamp: env.timestamp ?? 0, text: env.text ?? "")
        case "delta": return .delta(timestamp: env.timestamp ?? 0, text: env.text ?? "")
        case "tool": return env.call.map { .tool(timestamp: env.timestamp ?? 0, call: $0) }
        case "tool_result": return .toolResult(id: env.id ?? "", output: env.output ?? "", failed: env.failed ?? false)
        case "usage": return env.usage.map { .usage($0) }
        case "done": return .done(ready: env.ready ?? 0)
        case "error": return .error(text: env.text ?? "Unknown error")
        default: return nil
        }
    }
}
