import Testing
@testable import KeychainHelper

@Test func theProtocolHasAVersion() { #expect(KeychainHelperVersion.protocolVersion == 1) }
