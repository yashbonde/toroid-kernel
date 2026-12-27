/// Root state: owns the backend process, API client, and chat session models.
import SwiftUI
import ToroidCore

@MainActor
final class AppModel: ObservableObject {
    @Published var workspace: Workspace?
    @Published var models: [ModelInfo] = []
    @Published var selectedChatID: String?
    @Published var connectionError: String?

    /// Sentinel selection meaning "a fresh, not-yet-created chat".
    static let newChatID = "\u{0}new"

    let backend = BackendProcess()
    private(set) var client: APIClient?

    func connect() async {
        do {
            let (host, key) = try await backend.start()
            let client = APIClient(host: host)
            // The backend 401s every /api call until the printed launch key is
            // presented once; the response sets a 30-day pairing cookie.
            try await client.unlock(key: key)
            self.client = client
            workspace = try await client.workspace()
            models = try await client.models()
            if selectedChatID == nil { selectedChatID = Self.newChatID }
            connectionError = nil
        } catch {
            connectionError = error.localizedDescription
        }
    }

    func reloadWorkspace() async {
        guard let client else { return }
        do {
            workspace = try await client.workspace()
        } catch {
            connectionError = error.localizedDescription
        }
    }
}

@main
struct ToroidApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) var appDelegate
    @StateObject private var model = AppModel()

    var body: some Scene {
        WindowGroup("Toroid") {
            RootView()
                .environmentObject(model)
                .frame(minWidth: 900, minHeight: 600)
                .task { await model.connect() }
        }
        .commands {
            CommandGroup(replacing: .newItem) {
                Button("New Chat") { model.selectedChatID = AppModel.newChatID }
                    .keyboardShortcut("n", modifiers: .command)
                Button("Agent Builder…") { NotificationCenter.default.post(name: .openAgentBuilder, object: nil) }
                    .keyboardShortcut("b", modifiers: .command)
            }
        }
    }
}

extension Notification.Name {
    static let openAgentBuilder = Notification.Name("openAgentBuilder")
}

final class AppDelegate: NSObject, NSApplicationDelegate {
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { true }
}

struct RootView: View {
    @EnvironmentObject var model: AppModel
    @State private var showingAgentBuilder = false

    var body: some View {
        if let client = model.client {
            connectedView(client: client)
        } else if let error = model.connectionError {
            ContentUnavailableView {
                Label("Cannot reach the backend", systemImage: "exclamationmark.triangle")
            } description: {
                Text(error)
            } actions: {
                Button("Retry") { Task { await model.connect() } }
            }
            .frame(minWidth: 500, minHeight: 300)
        } else {
            ProgressView("Starting the Toroid backend…")
        }
    }

    private func connectedView(client: APIClient) -> some View {
        NavigationSplitView(columnVisibility: .constant(.all)) {
            SidebarView()
        } detail: {
            if let id = model.selectedChatID {
                ChatView(chatID: id == AppModel.newChatID ? "" : id)
            } else {
                Text("Select a chat or start a new one.")
                    .foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .navigationSplitViewColumnWidth(min: 220, ideal: 260)
        .environment(\.apiClient, client)
        .toolbar {
            ToolbarItem {
                Button {
                    showingAgentBuilder = true
                } label: {
                    Label("Agent Builder", systemImage: "slider.horizontal.3")
                }
            }
        }
        .onReceive(NotificationCenter.default.publisher(for: .openAgentBuilder)) { _ in
            showingAgentBuilder = true
        }
        .sheet(isPresented: $showingAgentBuilder) {
            AgentBuilderView()
                .environmentObject(model)
                .environment(\.apiClient, client)
        }
    }
}
