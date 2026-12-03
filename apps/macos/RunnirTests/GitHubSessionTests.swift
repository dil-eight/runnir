import Foundation
import Testing
@testable import Runnir

private actor ScriptedDeviceFlow: DeviceFlowServicing {
    var authorization = DeviceAuthorization(deviceCode: "dc", userCode: "ABCD-1234",
                                            verificationURL: URL(string: "https://github.com/login/device")!,
                                            expiresIn: .seconds(900), interval: .seconds(5))
    var requestError: DeviceFlowError?
    var answers: [Result<DeviceTokenPoll, DeviceFlowError>] = []
    var polls = 0
    var requests = 0
    var refreshAnswers: [Result<DeviceTokenGrant, DeviceFlowError>] = []
    var refreshedWith: [String] = []
    var holdingRefresh = false

    func set(answers: [Result<DeviceTokenPoll, DeviceFlowError>]) { self.answers = answers }
    func set(requestError: DeviceFlowError?) { self.requestError = requestError }
    func set(authorization: DeviceAuthorization) { self.authorization = authorization }
    func set(refreshAnswers: [Result<DeviceTokenGrant, DeviceFlowError>]) { self.refreshAnswers = refreshAnswers }

    func set(holdingRefresh: Bool) { self.holdingRefresh = holdingRefresh }

    func refresh(refreshToken: String) async throws -> DeviceTokenGrant {
        refreshedWith.append(refreshToken)
        while holdingRefresh { try await Task.sleep(for: .milliseconds(5)) }
        guard !refreshAnswers.isEmpty else { throw DeviceFlowError.network }
        return try refreshAnswers.removeFirst().get()
    }

    func requestAuthorization() async throws -> DeviceAuthorization {
        requests += 1
        if let requestError { throw requestError }
        return authorization
    }

    func poll(deviceCode: String) async throws -> DeviceTokenPoll {
        polls += 1
        guard !answers.isEmpty else { return .pending }
        return try answers.removeFirst().get()
    }
}

private actor FakeGitHubAPI: GitHubService {
    var userResult: Result<GitHubUser, GitHubAPIError> = .success(GitHubUser(id: 1, login: "octocat", name: nil))
    /// Answers given once, in order, before `userResult` applies.
    var queue: [Result<GitHubUser, GitHubAPIError>] = []
    func set(_ result: Result<GitHubUser, GitHubAPIError>) { userResult = result }
    func set(queue: [Result<GitHubUser, GitHubAPIError>]) { self.queue = queue }
    /// Keeps the first call waiting after it has taken its answer, so a test
    /// can change the credential while a request is out.
    var holdFirstCall = false
    private(set) var calls = 0
    func set(holdFirstCall: Bool) { self.holdFirstCall = holdFirstCall }
    func getCurrentUser() async throws -> GitHubUser {
        calls += 1
        let isFirst = calls == 1
        let answer = queue.isEmpty ? userResult : queue.removeFirst()
        if isFirst { while holdFirstCall { try await Task.sleep(for: .milliseconds(5)) } }
        return try answer.get()
    }
}

private actor FailingCredentialStore: CredentialStoring {
    func credential() async throws -> StoredCredential? { throw KeychainError.unhandledStatus(-25293) }
    func saveCredential(_ credential: StoredCredential) async throws { throw KeychainError.unhandledStatus(-25293) }
    func removeToken() async throws { throw KeychainError.unhandledStatus(-25293) }
}

/// Records requested sleeps and returns at once.
private final class SleepRecorder: @unchecked Sendable {
    private let lock = NSLock()
    private var recorded: [Duration] = []
    private var holding = false
    var sleeps: [Duration] { lock.withLock { recorded } }
    /// Keeps every sleep going until it is set back to false.
    var hold: Bool {
        get { lock.withLock { holding } }
        set { lock.withLock { holding = newValue } }
    }
    func sleep(_ duration: Duration) async throws {
        lock.withLock { recorded.append(duration) }
        while hold { try await Task.sleep(for: .milliseconds(5)) }
        await Task.yield()
    }
}

@MainActor
private struct Rig {
    let flow = ScriptedDeviceFlow()
    let api = FakeGitHubAPI()
    let credentials: any CredentialStoring
    let sleeper = SleepRecorder()
    let opened = OpenedURLs()
    let session: GitHubSession
    /// What was copied and opened, in order.
    var events: [String] { opened.events }

    init(credentials: any CredentialStoring = InMemoryCredentialStore(), offlineRetry: [Duration] = []) {
        self.credentials = credentials
        let opened = opened
        let sleeper = sleeper
        session = GitHubSession(deviceFlow: flow, credentials: credentials, api: api,
                                openURL: { opened.urls.append($0); opened.events.append("open \($0.absoluteString)") },
                                copyToClipboard: { opened.events.append("copy \($0)") },
                                sleep: { try await sleeper.sleep($0) },
                                offlineRetryDelays: offlineRetry)
    }
}

@MainActor
private final class OpenedURLs {
    var urls: [URL] = []
    var events: [String] = []
}

@MainActor
@Suite(.timeLimit(.minutes(1)))
struct GitHubSessionTests {
    @Test
    func signInStoresTheTokenOnlyInTheCredentialStoreAndShowsTheUser() async throws {
        let rig = Rig()
        await rig.flow.set(answers: [.success(.pending), .success(.authorized(.init(accessToken: "ghu_secret")))])
        rig.session.signIn()

        #expect(await eventually { rig.session.user?.login == "octocat" })
        #expect(try await rig.credentials.token() == "ghu_secret")
        #expect(rig.opened.urls == [URL(string: "https://github.com/login/device")!])
        #expect(rig.sleeper.sleeps == [GitHubSession.verificationDelay, .seconds(5), .seconds(5)])
        #expect(!String(describing: rig.session.connection).contains("ghu_secret"))
    }

    @Test
    func aPastedTokenIsSavedOnlyToTheCredentialStoreAndConfirmed() async throws {
        let rig = Rig()
        await rig.session.useToken("  github_pat_secret\n")
        #expect(rig.session.user?.login == "octocat")
        #expect(try await rig.credentials.token() == "github_pat_secret")
        #expect(!String(describing: rig.session.connection).contains("github_pat_secret"))
    }

    @Test
    func aPastedTokenGitHubRefusesIsForgotten() async throws {
        let rig = Rig()
        await rig.api.set(.failure(.authenticationFailed))
        await rig.session.useToken("ghp_revoked")
        #expect(rig.session.connection == .signedOut(.unexpected))
        #expect(try await rig.credentials.token() == nil)
    }

    @Test
    func theCodeIsCopiedBeforeGitHubOpens() async throws {
        let rig = Rig()
        await rig.flow.set(answers: Array(repeating: .success(.pending), count: 50))
        rig.session.signIn()
        #expect(await eventually { rig.opened.urls.count == 1 })
        #expect(rig.events == ["copy ABCD-1234", "open https://github.com/login/device"])
        #expect(rig.sleeper.sleeps.first == GitHubSession.verificationDelay)
        #expect(rig.session.codeCopied)
        #expect(rig.session.verificationOpensAt == nil)
        rig.session.cancelSignIn()
        #expect(!rig.session.codeCopied)
    }

    @Test
    func openingGitHubEarlySkipsTheAutomaticOpen() async throws {
        let rig = Rig()
        rig.sleeper.hold = true
        await rig.flow.set(answers: Array(repeating: .success(.pending), count: 50))
        rig.session.signIn()
        #expect(await eventually { rig.session.verificationOpensAt != nil })
        rig.session.openVerificationPage()
        rig.sleeper.hold = false
        #expect(await eventually { rig.sleeper.sleeps.count >= 2 })
        #expect(rig.opened.urls.count == 1)
        rig.session.cancelSignIn()
    }

    @Test
    func showsTheCodeWhileWaiting() async throws {
        let rig = Rig()
        await rig.flow.set(answers: Array(repeating: .success(.pending), count: 50))
        rig.session.signIn()
        #expect(await eventually {
            if case .waiting(let authorization, _) = rig.session.connection { authorization.userCode == "ABCD-1234" } else { false }
        })
        rig.session.cancelSignIn()
        #expect(rig.session.connection == .signedOut(nil))
        #expect(try await rig.credentials.token() == nil)
    }

    @Test
    func slowDownIncreasesTheIntervalAndIsShown() async throws {
        let rig = Rig()
        await rig.flow.set(answers: [.success(.slowDown(interval: nil)), .success(.slowDown(interval: .seconds(20))),
                                     .success(.authorized(.init(accessToken: "t")))])
        rig.session.signIn()
        #expect(await eventually { rig.session.user != nil })
        #expect(rig.sleeper.sleeps == [GitHubSession.verificationDelay, .seconds(5), .seconds(10), .seconds(20)])
    }

    @Test
    func declinedAndExpiredCodesEndWithAnActionableMessage() async throws {
        for (answer, problem) in [(DeviceTokenPoll.denied, GitHubSignInProblem.denied), (.expired, .expired)] {
            let rig = Rig()
            await rig.flow.set(answers: [.success(answer)])
            rig.session.signIn()
            #expect(await eventually { rig.session.connection == .signedOut(problem) })
            #expect(!problem.message.isEmpty)
        }
    }

    @Test
    func theCodeExpiresLocallyEvenIfGitHubKeepsSayingPending() async throws {
        let rig = Rig()
        await rig.flow.set(authorization: DeviceAuthorization(deviceCode: "dc", userCode: "C", verificationURL: URL(string: "https://github.com/login/device")!,
                                                              expiresIn: .zero, interval: .seconds(5)))
        rig.session.signIn()
        #expect(await eventually { rig.session.connection == .signedOut(.expired) })
        #expect(await rig.flow.polls == 0)
    }

    @Test
    func briefNetworkDropsAreRetriedButRepeatedOnesStop() async throws {
        let rig = Rig()
        await rig.flow.set(answers: [.failure(.network), .failure(.network), .success(.authorized(.init(accessToken: "t")))])
        rig.session.signIn()
        #expect(await eventually { rig.session.user != nil })

        let failing = Rig()
        await failing.flow.set(answers: Array(repeating: .failure(.network), count: 5))
        failing.session.signIn()
        #expect(await eventually { failing.session.connection == .signedOut(.network) })
        #expect(await failing.flow.polls == GitHubSession.maxConsecutiveNetworkFailures)
    }

    @Test
    func aDisabledDeviceFlowIsReportedAsNotConfigured() async throws {
        let rig = Rig()
        await rig.flow.set(requestError: .notConfigured)
        rig.session.signIn()
        #expect(await eventually { rig.session.connection == .signedOut(.notConfigured) })
    }

    @Test
    func aKeychainFailureDoesNotLeaveYouSignedIn() async throws {
        let rig = Rig(credentials: FailingCredentialStore())
        await rig.flow.set(answers: [.success(.authorized(.init(accessToken: "t")))])
        rig.session.signIn()
        #expect(await eventually { rig.session.connection == .signedOut(.keychain) })
    }

    @Test
    func anOfflineLaunchRecoversByItselfWhenGitHubAnswersAgain() async throws {
        let rig = Rig(credentials: InMemoryCredentialStore(token: "t"), offlineRetry: [.seconds(30), .seconds(60)])
        var changes = 0
        rig.session.onCredentialChange = { changes += 1 }
        await rig.api.set(.failure(.networkUnavailable))
        await rig.session.restore()
        #expect(rig.session.connection == .offline)
        #expect(await eventually { rig.sleeper.sleeps.count >= 2 }, "it keeps trying while offline")
        #expect(Array(rig.sleeper.sleeps.prefix(2)) == [.seconds(30), .seconds(60)])

        await rig.api.set(.success(GitHubUser(id: 1, login: "octocat", name: nil)))
        #expect(await eventually { rig.session.user?.login == "octocat" })
        #expect(changes >= 1, "the Core is told about the token")
        let settled = rig.sleeper.sleeps.count
        try await Task.sleep(for: .milliseconds(50))
        #expect(rig.sleeper.sleeps.count == settled, "no retries once signed in")
    }

    @Test
    func signingOutStopsTheOfflineRetry() async throws {
        let rig = Rig(credentials: InMemoryCredentialStore(token: "t"), offlineRetry: [.seconds(30)])
        await rig.api.set(.failure(.networkUnavailable))
        await rig.session.restore()
        await rig.session.signOut()
        await rig.api.set(.success(GitHubUser(id: 1, login: "octocat", name: nil)))
        try await Task.sleep(for: .milliseconds(50))
        #expect(rig.session.connection == .signedOut(nil))
    }

    @Test
    func aCancelledSignInFinishingLateDoesNotFreeTheNextOne() async {
        let rig = Rig()
        rig.session.signIn()
        #expect(await eventually { if case .waiting = rig.session.connection { true } else { false } })
        rig.session.cancelSignIn()
        rig.session.signIn()
        // Let the cancelled sign-in run to its end.
        try? await Task.sleep(for: .milliseconds(100))
        rig.session.signIn() // must be ignored: one sign-in is still running
        try? await Task.sleep(for: .milliseconds(50))
        #expect(await rig.flow.requests == 2)
        rig.session.cancelSignIn()
    }

    @Test
    func restoreConfirmsASavedTokenAndDropsARevokedOne() async throws {
        let saved = Rig(credentials: InMemoryCredentialStore(token: "t"))
        await saved.session.restore()
        #expect(saved.session.user?.login == "octocat")

        let revoked = Rig(credentials: InMemoryCredentialStore(token: "t"))
        await revoked.api.set(.failure(.authenticationFailed))
        await revoked.session.restore()
        #expect(revoked.session.connection == .signedOut(.sessionExpired))
        #expect(try await revoked.credentials.token() == nil)

        let offline = Rig(credentials: InMemoryCredentialStore(token: "t"))
        await offline.api.set(.failure(.networkUnavailable))
        await offline.session.restore()
        #expect(offline.session.connection == .offline)
        #expect(try await offline.credentials.token() == "t")

        // A failing GitHub is not a signed-out user: the sign-in is kept.
        for failure: GitHubAPIError in [.serverError(statusCode: 502), .invalidResponse] {
            let outage = Rig(credentials: InMemoryCredentialStore(token: "t"))
            await outage.api.set(.failure(failure))
            await outage.session.restore()
            #expect(outage.session.connection == .offline)
            #expect(try await outage.credentials.token() == "t")
        }

        let none = Rig()
        await none.session.restore()
        #expect(none.session.connection == .signedOut(nil))
    }

    @Test
    func signOutRemovesTheLocalToken() async throws {
        let rig = Rig(credentials: InMemoryCredentialStore(token: "t"))
        await rig.session.restore()
        await rig.session.signOut()
        #expect(rig.session.connection == .signedOut(nil))
        #expect(try await rig.credentials.token() == nil)
    }
    // MARK: Renewing the token

    private static let octocat = GitHubUser(id: 1, login: "octocat", name: nil)
    private static func stored(expiresIn seconds: TimeInterval) -> StoredCredential {
        StoredCredential(accessToken: "old", refreshToken: "r1",
                         expiresAt: Date().addingTimeInterval(seconds),
                         refreshExpiresAt: Date().addingTimeInterval(86_400))
    }
    private static let newGrant = DeviceTokenGrant(accessToken: "new", refreshToken: "r2",
                                                   expiresIn: .seconds(28_800), refreshTokenExpiresIn: .seconds(15_000_000))

    @Test
    func anExpiredTokenIsRenewedAtLaunchInsteadOfSigningOut() async throws {
        let rig = Rig(credentials: InMemoryCredentialStore(credential: Self.stored(expiresIn: -60)))
        rig.sleeper.hold = true
        await rig.api.set(queue: [.failure(.authenticationFailed), .success(Self.octocat)])
        await rig.flow.set(refreshAnswers: [.success(Self.newGrant)])
        await rig.session.restore()
        #expect(rig.session.user?.login == "octocat")
        #expect(await rig.flow.refreshedWith == ["r1"])
        let saved = try #require(try await rig.credentials.credential())
        #expect(saved.accessToken == "new" && saved.refreshToken == "r2", "both halves of the new pair are saved")
        #expect(saved.expiresAt != nil)
    }

    @Test
    func aRefusedRefreshTokenEndsTheSignIn() async throws {
        let rig = Rig(credentials: InMemoryCredentialStore(credential: Self.stored(expiresIn: -60)))
        rig.sleeper.hold = true
        await rig.api.set(.failure(.authenticationFailed))
        await rig.flow.set(refreshAnswers: [.failure(.rejected("bad_refresh_token"))])
        await rig.session.restore()
        #expect(rig.session.connection == .signedOut(.sessionExpired))
        #expect(try await rig.credentials.credential() == nil)
    }

    @Test
    func anUnreachableGitHubKeepsTheRefreshToken() async throws {
        let rig = Rig(credentials: InMemoryCredentialStore(credential: Self.stored(expiresIn: -60)))
        rig.sleeper.hold = true
        await rig.api.set(.failure(.authenticationFailed))
        await rig.flow.set(refreshAnswers: [.failure(.network)])
        await rig.session.restore()
        #expect(rig.session.connection == .offline)
        #expect(try await rig.credentials.credential()?.refreshToken == "r1")
    }

    @Test
    func aRejectionFromTheCoreRenewsTheTokenAndStaysSignedIn() async throws {
        let rig = Rig(credentials: InMemoryCredentialStore(credential: Self.stored(expiresIn: 3600)))
        rig.sleeper.hold = true
        await rig.session.restore()
        var changes = 0
        rig.session.onCredentialChange = { changes += 1 }
        await rig.flow.set(refreshAnswers: [.success(Self.newGrant)])

        await rig.session.tokenWasRejected()
        #expect(rig.session.user?.login == "octocat")
        #expect(changes == 1, "the Core gets the new token")
        #expect(await rig.session.currentToken() == "new")

        // A second rejection that was already on its way carries the old token.
        await rig.session.tokenWasRejected()
        #expect(await rig.flow.refreshedWith == ["r1"], "the rotated refresh token is not spent twice")
        #expect(rig.session.user != nil)
    }

    @Test
    func aRejectionWithoutARefreshTokenSignsOut() async throws {
        let rig = Rig(credentials: InMemoryCredentialStore(token: "github_pat_x"))
        await rig.session.restore()
        await rig.session.tokenWasRejected()
        #expect(rig.session.connection == .signedOut(.sessionExpired))
        #expect(try await rig.credentials.credential() == nil)
        #expect(await rig.flow.refreshedWith.isEmpty)
    }

    @Test
    func aRejectionWithARefusedRefreshTokenSignsOut() async throws {
        let rig = Rig(credentials: InMemoryCredentialStore(credential: Self.stored(expiresIn: 3600)))
        rig.sleeper.hold = true
        await rig.session.restore()
        await rig.flow.set(refreshAnswers: [.failure(.rejected("bad_refresh_token"))])
        await rig.session.tokenWasRejected()
        #expect(rig.session.connection == .signedOut(.sessionExpired))
        #expect(try await rig.credentials.credential() == nil)
    }

    @Test
    func theTokenIsRenewedBeforeItExpires() async throws {
        let rig = Rig(credentials: InMemoryCredentialStore(credential: Self.stored(expiresIn: 120)))
        rig.sleeper.hold = true
        await rig.flow.set(refreshAnswers: [.success(Self.newGrant)])
        var changes = 0
        rig.session.onCredentialChange = { changes += 1 }
        await rig.session.restore()
        #expect(await eventuallyAsync { (try? await rig.credentials.credential())?.accessToken == "new" })
        #expect(await rig.flow.refreshedWith == ["r1"])
        #expect(await eventually { changes >= 2 }, "the Core is told once for the restore and once for the renewal")
        rig.sleeper.hold = false
        await rig.session.signOut()
    }

    @Test
    func aTokenFarFromExpiryWaitsForItsTime() async throws {
        let rig = Rig(credentials: InMemoryCredentialStore(credential: Self.stored(expiresIn: 28_800)))
        rig.sleeper.hold = true
        await rig.session.restore()
        #expect(await eventually { !rig.sleeper.sleeps.isEmpty })
        let wait = try #require(rig.sleeper.sleeps.first)
        #expect(wait > .seconds(28_100) && wait <= .seconds(28_200), "ten minutes before the expiry")
        #expect(await rig.flow.refreshedWith.isEmpty)
        await rig.session.signOut()
    }

    @Test
    func signInKeepsTheRefreshTokenAndWhenItExpires() async throws {
        let rig = Rig()
        await rig.flow.set(answers: [.success(.authorized(Self.newGrant))])
        rig.session.signIn()
        #expect(await eventually { rig.session.user != nil })
        let saved = try #require(try await rig.credentials.credential())
        #expect(saved.refreshToken == "r2")
        #expect(saved.expiresAt != nil && saved.refreshExpiresAt != nil)
        await rig.session.signOut()
    }

    @Test
    func aLateRefusalDoesNotSignOutTheSignInThatReplacedIt() async throws {
        let rig = Rig(credentials: InMemoryCredentialStore(credential: Self.stored(expiresIn: 3600)))
        rig.sleeper.hold = true
        await rig.session.restore()
        await rig.flow.set(holdingRefresh: true)
        await rig.flow.set(refreshAnswers: [.failure(.rejected("bad_refresh_token"))])
        let session = rig.session
        let rejection = Task { await session.tokenWasRejected() }
        #expect(await eventuallyAsync { await rig.flow.refreshedWith == ["r1"] })

        await rig.session.signOut()
        await rig.session.useToken("github_pat_new")
        #expect(rig.session.user?.login == "octocat")

        await rig.flow.set(holdingRefresh: false)
        await rejection.value
        #expect(rig.session.user?.login == "octocat", "the new sign-in stays")
        #expect(try await rig.credentials.token() == "github_pat_new")
    }

    @Test
    func aRejectionFromTheCoreOfAReplacedTokenKeepsTheNewOne() async throws {
        let rig = Rig(credentials: InMemoryCredentialStore(token: "github_pat_a"))
        await rig.session.restore()
        let askedAt = rig.session.credentialEpoch

        await rig.session.useToken("github_pat_b")
        #expect(rig.session.user?.login == "octocat")
        var changes = 0
        rig.session.onCredentialChange = { changes += 1 }

        // The Core asked GitHub with A; the answer comes after B was saved.
        await rig.session.tokenWasRejected(epoch: askedAt)
        #expect(rig.session.user?.login == "octocat")
        #expect(try await rig.credentials.token() == "github_pat_b")
        #expect(changes == 1, "the Core is handed the current token again")

        // A rejection of the token that is saved now still ends the sign-in.
        await rig.session.tokenWasRejected(epoch: rig.session.credentialEpoch)
        #expect(rig.session.connection == .signedOut(.sessionExpired))
        #expect(try await rig.credentials.token() == nil)
    }

    @Test
    func aRequestWithTheOldTokenThatGitHubRefusesLateKeepsTheNewToken() async throws {
        let rig = Rig(credentials: InMemoryCredentialStore(token: "github_pat_a"))
        // The request with A is answered 401, the one with B succeeds.
        await rig.api.set(queue: [.failure(.authenticationFailed), .success(GitHubUser(id: 1, login: "octocat", name: nil))])
        await rig.api.set(holdFirstCall: true)
        let session = rig.session
        let restoring = Task { await session.restore() }
        #expect(await eventuallyAsync { await rig.api.calls == 1 })

        await rig.session.useToken("github_pat_b")
        #expect(rig.session.user?.login == "octocat")

        await rig.api.set(holdFirstCall: false)
        await restoring.value
        #expect(rig.session.user?.login == "octocat", "the sign-in with the new token stays")
        #expect(try await rig.credentials.token() == "github_pat_b")
        #expect(await rig.flow.refreshedWith.isEmpty)
    }
}
