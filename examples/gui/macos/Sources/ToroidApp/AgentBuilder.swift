/// Agent builder: configure instructions, model, tools, and delegation.
import SwiftUI
import ToroidCore

@MainActor
final class AgentBuilderModel: ObservableObject {
    @Published var name = ""
    @Published var model = ""
    @Published var system = ""
    @Published var thinking = "low"
    @Published var computer = true
    @Published var skills = true
    @Published var delegate = true
    @Published var message: String?
    @Published var saving = false

    var settings: AgentSettings {
        AgentSettings(model: model, thinking: thinking, system: system, computer: computer, skills: skills, delegate: delegate)
    }

    func save(client: APIClient) async {
        let trimmed = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { message = "Choose a name."; return }
        saving = true
        defer { saving = false }
        do {
            _ = try await client.saveAgent(name: trimmed, settings: settings)
            message = "Saved “\(trimmed)”."
            name = ""
        } catch {
            message = error.localizedDescription
        }
    }
}

struct AgentBuilderView: View {
    @EnvironmentObject var appModel: AppModel
    @Environment(\.apiClient) var client
    @Environment(\.dismiss) var dismiss
    @StateObject private var builder = AgentBuilderModel()

    var body: some View {
        VStack(spacing: 0) {
            Form {
                Section("Identity") {
                    TextField("Name", text: $builder.name)
                }
                Section("Model") {
                    Picker("Model", selection: $builder.model) {
                        Text("Server default").tag("")
                        ForEach(appModel.models) { info in
                            Text(info.name ?? info.id).tag(info.id)
                        }
                    }
                    Picker("Thinking", selection: $builder.thinking) {
                        Text("None").tag("none")
                        Text("Low").tag("low")
                        Text("High").tag("high")
                    }
                }
                Section("Instructions") {
                    TextField("Extra instructions for the system prompt", text: $builder.system, axis: .vertical)
                        .lineLimit(3...8)
                }
                Section("Tools") {
                    Toggle("Computer (shell, files)", isOn: $builder.computer)
                    Toggle("Local skills", isOn: $builder.skills)
                    Toggle("Delegation (subagents)", isOn: $builder.delegate)
                }
                if let message = builder.message {
                    Text(message).foregroundStyle(.secondary)
                }
            }
            .formStyle(.grouped)
            HStack {
                Button("Cancel") { dismiss() }
                Spacer()
                Button("Save Agent") {
                    guard let client else { return }
                    Task { await builder.save(client: client) }
                }
                .keyboardShortcut(.defaultAction)
                .disabled(builder.saving || builder.name.trimmingCharacters(in: .whitespaces).isEmpty)
            }
            .padding(12)
        }
        .frame(minWidth: 420, minHeight: 480)
    }
}
