/// One open conversation: transcript, streaming state, composer.
import SwiftUI
import ToroidCore

@MainActor
final class ChatModel: ObservableObject {
    @Published private(set) var detail: ChatDetail?
    @Published var draftText = ""
    @Published var running = false
    @Published var streamError: String?
    private var runID: String?
    private var streamTask: Task<Void, Never>?

    private var pendingDeltas: [String] = []

    let chatID: String  // empty string means a brand-new chat
    let client: APIClient
    var onFinished: (() async -> Void)?
    var isNew: Bool { chatID.isEmpty }

    init(chatID: String, client: APIClient) {
        self.chatID = chatID
        self.client = client
    }

    func load(live: Bool = true) async {
        guard !isNew else { return }
        do {
            detail = try await client.chat(chatID, live: live)
            if let stream = detail?.stream, !stream.isEmpty {
                follow(stream)
            }
        } catch {
            streamError = error.localizedDescription
        }
    }

    func send(agent: String, model: String) async {
        let text = draftText.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty, !running else { return }
        draftText = ""
        running = true
        streamError = nil
        pendingDeltas = []
        do {
            // `turn` consumes the NDJSON stream to completion. Passing nil chat
            // makes the backend mint a new session id, returned via the frame stream.
            try await client.turn(.init(
                model: model, workspace: "", chat: isNew ? nil : chatID, agent: agent, text: text
            )) { [weak self] frame in
                Task { @MainActor in self?.apply(frame) }
            }
        } catch {
            streamError = error.localizedDescription
        }
        running = false
        runID = nil
        await load()
        await onFinished?()
    }

    func stop() {
        streamTask?.cancel()
        if let runID {
            Task { try? await client.stop(chatID, runID) }
        }
    }

    private func follow(_ run: String) {
        runID = run
        running = true
        // The web client reconnects via GET stream/{run}; a full native port
        // would consume that endpoint here. For now the turn handler above
        // covers the initiated case; reopened chats refetch on load.
    }

    private func apply(_ frame: Frame) {
        var d = detail ?? ChatDetail(ready: 0, stream: "", messages: [], agent: "base", draft: nil,
            options: ChatOptions(workspace: "", cwd: "", model: ""), usage: Usage(spendUSD: nil, estimatedSpend: false, used: nil, window: 0, model: nil))
        switch frame {
        case .accepted(let timestamp, let text):
            d.messages.append(Message(role: "user", text: text, comments: nil, timestamp: timestamp, point: nil))
        case .delta(_, let text):
            pendingDeltas.append(text)
            streamText = pendingDeltas.joined()
        case .tool(let timestamp, let call):
            flushDelta(into: &d, timestamp: timestamp)
            d.messages.append(Message(role: "assistant", text: nil, call: call, comments: nil, timestamp: timestamp, point: nil))
        case .toolResult(let id, let output, let failed):
            for index in d.messages.indices {
                if d.messages[index].call?.id == id {
                    d.messages[index].call?.output = output
                    d.messages[index].call?.failed = failed
                }
            }
        case .usage(let usage):
            d.usage = usage
        case .done(let ready):
            flushDelta(into: &d, timestamp: Int64(Date().timeIntervalSince1970 * 1000))
            d.ready = ready
        case .error(let text):
            flushDelta(into: &d, timestamp: Int64(Date().timeIntervalSince1970 * 1000))
            streamError = text
        }
        detail = d
    }

    @Published var streamText = ""

    private func flushDelta(into d: inout ChatDetail, timestamp: Int64) {
        guard !pendingDeltas.isEmpty else { return }
        let joined = pendingDeltas.joined()
        pendingDeltas = []
        streamText = ""
        d.messages.append(Message(role: "assistant", text: joined, comments: nil, timestamp: timestamp, point: nil))
    }
}

struct ChatView: View {
    @EnvironmentObject var appModel: AppModel
    @Environment(\.apiClient) var client
    @StateObject private var chat: ChatModelHolder

    init(chatID: String) {
        _chat = StateObject(wrappedValue: ChatModelHolder(id: chatID))
    }

    var body: some View {
        if let client {
            content(client: client)
        } else {
            ProgressView()
        }
    }

    @ViewBuilder
    private func content(client: APIClient) -> some View {
        let model = chat.ensure(client: client, onFinished: { await appModel.reloadWorkspace() })
        return VStack(spacing: 0) {
            transcript(model)
            composer(model)
        }
        .navigationTitle(chat.title ?? "Chat")
        .task { await model.load() }
    }

    private func transcript(_ model: ChatModel) -> some View {
        let displayMessages: [Message] = model.detail?.messages ?? []
        return ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 12) {
                    ForEach(displayMessages) { message in
                        MessageView(message: message)
                            .id(message.id)
                    }
                    if !model.streamText.isEmpty {
                        MessageView(message: Message(role: "assistant", text: model.streamText, comments: nil, timestamp: nil, point: "streaming"))
                            .id("streaming")
                    }
                    if model.streamError != nil {
                        Label(model.streamError ?? "", systemImage: "exclamationmark.triangle")
                            .foregroundStyle(.orange)
                    }
                }
                .padding()
            }
            .onChange(of: model.streamText) { _, _ in proxy.scrollTo("streaming", anchor: .bottom) }
            .onChange(of: model.detail?.messages.count) { _, _ in proxy.scrollTo(model.detail?.messages.last?.id, anchor: .bottom) }
        }
    }

    private func composer(_ model: ChatModel) -> some View {
        HStack(alignment: .bottom) {
            TextField("Message Toroid…", text: Binding(get: { model.draftText }, set: { model.draftText = $0 }), axis: .vertical)
                .textFieldStyle(.plain)
                .lineLimit(1...6)
                .onSubmit { Task { await model.send(agent: "base", model: "") } }
            if model.running {
                Button {
                    model.stop()
                } label: {
                    Image(systemName: "stop.fill")
                }
                .help("Stop the current reply")
            } else {
                Button {
                    Task { await model.send(agent: "base", model: "") }
                } label: {
                    Image(systemName: "arrow.up.circle.fill")
                }
                .disabled(model.draftText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }
        }
        .padding(12)
        .background(.bar)
    }
}

/// `ChatView` is recreated per chat id; the holder keeps one ChatModel per id.
@MainActor
final class ChatModelHolder: ObservableObject {
    private var model: ChatModel?
    private let id: String
    var title: String?

    init(id: String) { self.id = id }

    func ensure(client: APIClient, onFinished: (() async -> Void)? = nil) -> ChatModel {
        if let model {
            if let onFinished { model.onFinished = onFinished }
            return model
        }
        let model = ChatModel(chatID: id, client: client)
        if id.isEmpty {
            // Working title for an unsent new chat; the sidebar shows the real
            // title once the workspace reloads.
            title = "New Chat"
        }
        model.onFinished = onFinished
        self.model = model
        return model
    }
}

struct MessageView: View {
    let message: Message

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            if let call = message.call {
                ToolCallView(call: call)
            } else if let text = message.text {
                Text(LocalizedStringKey(markdownSafe(text)))
                    .textSelection(.enabled)
            }
            if let comments = message.comments, !comments.isEmpty {
                ForEach(comments, id: \.quote) { comment in
                    HStack(alignment: .top, spacing: 6) {
                        Image(systemName: "quote.opening")
                            .foregroundStyle(.secondary)
                        VStack(alignment: .leading) {
                            Text(comment.quote).font(.caption).italic().foregroundStyle(.secondary)
                            Text(comment.note).font(.caption)
                        }
                    }
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: message.role == "user" ? .trailing : .leading)
    }

    private func markdownSafe(_ text: String) -> String { text }
}

struct ToolCallView: View {
    let call: ToolCall

    var body: some View {
        DisclosureGroup {
            VStack(alignment: .leading, spacing: 8) {
                if let output = call.output {
                    ScrollView {
                        Text(output)
                            .font(.system(.caption, design: .monospaced))
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .frame(maxHeight: 240)
                }
            }
            .padding(.top, 4)
        } label: {
            HStack {
                Image(systemName: call.failed == true ? "xmark.octagon" : "wrench.and.screwdriver")
                    .foregroundStyle(call.failed == true ? .red : .secondary)
                Text(call.name).font(.caption).monospaced()
                if call.output == nil { ProgressView().controlSize(.small) }
            }
        }
    }
}
