import Foundation

/// The lines a job's node says about its token permissions.
enum JobPermissionsText {
    /// The called workflow asks for more than the job gives: GitHub fails
    /// the run when it starts.
    static func lacks(_ permissions: CoreJobPermissions?) -> Bool {
        !(permissions?.called?.missing.isEmpty ?? true)
    }

    static func lines(_ permissions: CoreJobPermissions) -> [String] {
        var out: [String]
        switch permissions.source {
        case .job: out = ["Permissions, set on the job: \(granted(permissions))"]
        case .workflow: out = ["Permissions, set on the workflow: \(granted(permissions))"]
        case .repositoryDefault: out = ["Permissions: the repository's default on GitHub (not known to Runnir)"]
        case .unknown: out = ["Permissions: set by an expression or a block Runnir cannot read"]
        }
        guard let called = permissions.called else { return out }
        switch called.state {
        case .remote:
            out.append("The called workflow is in another repository: its permissions are not known without the network")
        case .unreadable:
            out.append("The called workflow's file is missing or does not parse")
        case .callerUnknown:
            if !called.asked.isEmpty {
                out.append("The called workflow asks for \(list(called.asked)); give this job a permissions: block to check it")
            }
        case .read:
            if !called.missing.isEmpty {
                let missing = called.missing.map { "\($0.scope): \(word($0.asked)) (given \(word($0.given)))" }.joined(separator: ", ")
                out.append("The called workflow asks for more than this job gives: \(missing). "
                    + "Add them to this job's permissions: block, or GitHub fails the run when it starts")
            } else if !called.asked.isEmpty {
                out.append("The called workflow asks for \(list(called.asked))")
            }
        }
        return out
    }

    private static func granted(_ permissions: CoreJobPermissions) -> String {
        switch permissions.all {
        case "read-all", "write-all": permissions.all
        case "none": "No permissions"
        default: permissions.scopes.isEmpty ? "No permissions" : list(permissions.scopes)
        }
    }

    private static func list(_ scopes: [CoreJobPermissions.Scope]) -> String {
        scopes.map { "\($0.scope): \(word($0.level))" }.joined(separator: ", ")
    }

    private static func word(_ level: CoreJobPermissions.Level) -> String {
        switch level {
        case .none: "none"
        case .read: "read"
        case .write: "write"
        }
    }
}
