import Foundation
import Testing
@testable import Runnir

/// contracts/fixtures/value-sets.json holds the Core's valuesets package,
/// which answers runnir_list_value_sets without the app, to what the app's
/// Secrets and Variables pane shows. This side proves the expectations
/// against the app.
@MainActor
struct ValueSetsFixtureTests {
    struct Fixture: Decodable { let cases: [Case] }
    struct Case: Decodable {
        let name: String
        let workflows: [Workflow]
        let environments: [String]?
        let saved: [Saved]
        let want: [Set]
    }
    struct Workflow: Decodable {
        let id: String
        let secrets: [String]
        let variables: [String]
        let jobs: [Job]
    }
    struct Job: Decodable {
        let id: String
        var environment: String?
        var environment_expression: Bool?
        let secrets: [String]
        let variables: [String]
    }
    struct Saved: Decodable {
        let name: String
        let secret: Bool
        var environment: String?
        let value: String
    }
    struct Set: Decodable, Equatable, CustomStringConvertible {
        let name: String
        let stale: Bool
        let names: [Name]
        var description: String { "\(name)\(stale ? " (stale)" : ""): \(names)" }
    }
    struct Name: Decodable, Equatable, CustomStringConvertible {
        let name: String
        let secret: Bool
        let state: String
        var value: String?
        var description: String { "\(secret ? "secret" : "variable") \(name) \(state)\(value.map { " = \($0)" } ?? "")" }
    }

    static func cases() throws -> [Case] {
        let url = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .appendingPathComponent("../../../contracts/fixtures/value-sets.json").standardizedFileURL
        return try JSONDecoder().decode(Fixture.self, from: Data(contentsOf: url)).cases
    }

    static func state(_ state: CoreMcpValueState) -> String {
        switch state {
        case .saved: "saved"
        case .fromRepository: "from_repository"
        case .missing: "missing"
        case .notNeeded: "not_needed"
        }
    }

    @Test func theAppAnswersEveryCase() async throws {
        let cases = try Self.cases()
        #expect(cases.count >= 8)
        for fixture in cases {
            let workspaceID = UUID()
            var values: [LocalRunValueKey: String] = [:]
            for saved in fixture.saved {
                values[LocalRunValueKey(kind: saved.secret ? .secret : .variable, name: saved.name, environment: saved.environment)] = saved.value
            }
            let workflows = fixture.workflows.map { workflow in
                CoreWorkflow(id: workflow.id, name: workflow.id, triggers: ["push"], jobs: workflow.jobs.map {
                    CoreJob(id: $0.id, name: $0.id, needs: [], environment: $0.environment ?? "",
                            environmentExpression: $0.environment_expression ?? false, secrets: $0.secrets, variables: $0.variables)
                }, parseError: nil, secrets: workflow.secrets, variables: workflow.variables)
            }
            let model = WorkspaceValuesModel()
            await model.load(workspaceID: workspaceID, workflows: workflows,
                             store: InMemoryLocalRunValueStore(values: [workspaceID: values]))
            if let environments = fixture.environments { model.update(environments: environments) }
            let got = McpValueSetsBuilder.sets(of: model, workspace: "repo").sets.map { set in
                Set(name: set.name, stale: set.stale, names: set.names.map {
                    Name(name: $0.name, secret: $0.secret, state: Self.state($0.state), value: $0.value)
                })
            }
            #expect(got == fixture.want, "\(fixture.name)")
        }
    }
}
