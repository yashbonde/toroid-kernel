import SwiftUI
import ToroidCore

private struct APIClientKey: EnvironmentKey {
    static let defaultValue: APIClient? = nil
}

extension EnvironmentValues {
    var apiClient: APIClient? {
        get { self[APIClientKey.self] }
        set { self[APIClientKey.self] = newValue }
    }
}

struct SidebarView: View {
    @EnvironmentObject var model: AppModel
    @Environment(\.apiClient) var client

    var body: some View {
        List(selection: $model.selectedChatID) {
            Section {
                Button {
                    model.selectedChatID = AppModel.newChatID
                } label: {
                    Label("New Chat", systemImage: "plus.circle")
                }
                .buttonStyle(.plain)
                .foregroundStyle(.primary)
            }
            Section("Pinned") {
                ForEach(model.workspace?.chats.filter(\.pinned) ?? []) { chat in
                    row(chat)
                }
            }
            Section("Recent") {
                ForEach(model.workspace?.chats.filter { !$0.pinned } ?? []) { chat in
                    row(chat)
                }
            }
        }
        .listStyle(.sidebar)
        .overlay {
            if model.workspace?.chats.isEmpty != false {
                Text("No chats yet").foregroundStyle(.secondary)
            }
        }
    }

    @ViewBuilder
    private func row(_ chat: Chat) -> some View {
        HStack {
            if chat.ready > (chat.seen ?? 0) {
                Circle().fill(.green).frame(width: 8, height: 8)
            }
            VStack(alignment: .leading, spacing: 2) {
                Text(chat.title).lineLimit(1)
                if let stream = chat.stream, !stream.isEmpty {
                    Text("streaming…").font(.caption).foregroundStyle(.green)
                }
            }
            Spacer()
        }
        .tag(chat.id)
        .contextMenu {
            Button(chat.pinned ? "Unpin" : "Pin") {
                Task {
                    try? await client?.pin(chat.id, !chat.pinned)
                    await model.reloadWorkspace()
                }
            }
        }
    }
}
