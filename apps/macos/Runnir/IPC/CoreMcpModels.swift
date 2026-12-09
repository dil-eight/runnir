import Foundation

/// What the Core asks the app for an MCP tool
/// (docs/superpowers/specs/2026-11-09-mcp-full-control-design.md).
enum CoreMcpTool: Equatable, Sendable {
    case listValueSets
    case setValues
    /// The registered workspaces.
    case listWorkspaces
    /// A workspace ready to use: its window opened when none shows it.
    case openWorkspace
    /// The saved values of the keys asked, for a local run the Core starts.
    case readRunValues
    /// A yes before macOS jobs run without the macOS sandbox.
    case confirmUnsandboxed
    /// A local run the Core started: the workspace's window shows it.
    case showLocalRun
}

/// A name and its value from an MCP client. Its description never shows the
/// value, so a secret cannot end up in a log by printing the request.
struct CoreMcpValue: Equatable, Sendable, CustomStringConvertible {
    let name: String
    let value: String
    var description: String { "\(name)=…" }
}

/// A call of an MCP client, waiting in the Core for the app's answer.
struct CoreMcpRequest: Equatable, Identifiable, Sendable {
    let id: String
    /// The client's name from its initialize request ("claude-code").
    let client: String
    let tool: CoreMcpTool
    /// A registered workspace's folder or its name.
    let repository: String
    /// "Repository" or an environment's name; empty for a list.
    let set: String
    let secrets: [CoreMcpValue]
    let variables: [CoreMcpValue]
    /// The tool changes something: refused while actions are turned off.
    var action = false
    /// For `.readRunValues`: the keys to read.
    var keys: [LocalRunValueKey] = []
    /// For `.confirmUnsandboxed`: the macOS jobs ("CI › build-ios").
    var jobs: [String] = []
    /// For `.showLocalRun`.
    var executionID = ""
    /// When the Core stops waiting and tells the client nothing happened,
    /// unless the app claimed the request first.
    var expiresAt: Date?
    /// Only says that the request with this id no longer waits: what asks
    /// about it comes down.
    var withdrawn = false
}

/// The saved values of the keys a local run asked for. A key asked that is
/// in neither holds no saved value. Its description never shows a value.
struct CoreMcpRunValues: Equatable, Sendable, CustomStringConvertible {
    var values: [LocalRunValueKey: String] = [:]
    /// Saved, but Keychain would not give the value.
    var refused: Set<LocalRunValueKey> = []
    var description: String { "\(values.count) values, \(refused.count) refused" }
}

struct CoreMcpWorkspace: Equatable, Sendable {
    let name: String
    let path: String
    let workspaceID: UUID
    /// A window shows it.
    let open: Bool
}

struct CoreMcpOpenedWorkspace: Equatable, Sendable {
    let workspace: CoreMcpWorkspace
    /// The Core's id of its repository.
    let repositoryID: String
    let branch: String
    /// Settings: local runs use the act installed on this Mac.
    var useInstalledAct = false
}

enum CoreMcpValueState: Equatable, Sendable {
    case saved
    /// An environment without its own value: its jobs get the Repository's.
    case fromRepository
    /// Some job would get an empty value.
    case missing
    /// No job needs a value here.
    case notNeeded
}

struct CoreMcpValueName: Equatable, Sendable {
    let name: String
    let secret: Bool
    let state: CoreMcpValueState
    /// A saved variable's value; never a secret's.
    var value: String? = nil
}

struct CoreMcpValueSet: Equatable, Sendable {
    /// "Repository" or an environment's name.
    let name: String
    var stale = false
    let names: [CoreMcpValueName]
}

struct CoreMcpValueSets: Equatable, Sendable {
    let workspace: String
    let sets: [CoreMcpValueSet]
}

struct CoreMcpSaved: Equatable, Sendable {
    let workspace: String
    let set: String
    let secrets: [String]
    let variables: [String]
}

/// The app's answer to an MCP request.
enum CoreMcpAnswer: Equatable, Sendable {
    case sets(CoreMcpValueSets)
    case saved(CoreMcpSaved)
    case workspaces([CoreMcpWorkspace])
    case workspace(CoreMcpOpenedWorkspace)
    case runValues(CoreMcpRunValues)
    /// Yes: the user confirmed, or the run is shown.
    case done
    /// Why not, said to the MCP client as it is.
    case refusal(String)
}
