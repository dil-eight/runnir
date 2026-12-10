import Foundation

/// Answers one request. Never writes a value anywhere but the answer.
public struct Helper: Sendable {
    let prefix: String
    let store: any KeychainStore
    let parentIsTrusted: @Sendable () -> Bool

    public init(prefix: String, store: any KeychainStore, parentIsTrusted: @escaping @Sendable () -> Bool) {
        self.prefix = prefix
        self.store = store
        self.parentIsTrusted = parentIsTrusted
    }

    public func answer(_ data: Data) -> Data {
        let out: [String: Any]
        if !parentIsTrusted() {
            out = ["error": Sentence.untrusted]
        } else if data.count > maxRequestBytes {
            out = ["error": Sentence.unreadable]
        } else if let request = try? JSONDecoder().decode(Request.self, from: data) {
            out = handle(request)
        } else {
            out = ["error": Sentence.unreadable]
        }
        return (try? JSONSerialization.data(withJSONObject: out, options: [.sortedKeys])) ?? Data(#"{"error":"?"}"#.utf8)
    }

    /// The service when it is one of this build's own: its sign-ins or the
    /// values of one workspace.
    func ours(_ service: String?) -> String? {
        guard let service else { return nil }
        if service == prefix + ".github" { return service }
        let values = prefix + ".run-values."
        return service.hasPrefix(values) && service.count > values.count ? service : nil
    }

    func handle(_ request: Request) -> [String: Any] {
        if request.op == .hello { return ["version": 1, "prefix": prefix] }
        guard let service = ours(request.service) else { return ["error": Sentence.notOurs] }
        do {
            switch request.op {
            case .hello:
                return [:]
            case .accounts:
                return ["accounts": try store.accounts(service: service)]
            case .read:
                var values: [String: String] = [:]
                var refused: [String] = []
                for account in request.accounts ?? [] {
                    do {
                        if let value = try store.read(service: service, account: account) { values[account] = value }
                    } catch {
                        refused.append(account)
                    }
                }
                return ["values": values, "refused": refused]
            case .write:
                guard let account = request.account, let value = request.value else { return ["error": Sentence.unreadable] }
                try store.write(service: service, account: account, value: value, label: request.label ?? "Runnir")
                return [:]
            case .delete:
                guard let account = request.account else { return ["error": Sentence.unreadable] }
                try store.delete(service: service, account: account)
                return [:]
            }
        } catch let failure as KeychainFailure {
            return ["error": Sentence.failed(failure.status)]
        } catch {
            return ["error": Sentence.failed(-1)]
        }
    }
}
