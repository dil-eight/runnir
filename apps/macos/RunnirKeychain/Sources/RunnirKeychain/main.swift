import Foundation
import KeychainHelper

// RunnirKeychain answers one request of `runnir` (ADR 0009). It never
// writes a value to its diagnostics.
guard let application = ownApplicationIdentifier(), let ours = build(of: application),
      let team = application.split(separator: ".").first.map(String.init) else {
    FileHandle.standardError.write(Data("RunnirKeychain: this build has no application identifier\n".utf8))
    exit(1)
}
let input = FileHandle.standardInput.readData(ofLength: maxRequestBytes + 1)
let helper = Helper(prefix: ours.prefix, store: SharedGroupStore(group: ours.group), parentIsTrusted: { parentIsOfTeam(team) })
FileHandle.standardOutput.write(helper.answer(input))
