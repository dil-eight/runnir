import AppKit
import Foundation
import Observation

/// Why signing in or restoring the account stopped; each case has text the
/// user can act on.
enum GitHubSignInProblem: Equatable, Sendable {
    case denied
    case expired
    case notConfigured
    case network
    case rateLimited
    case keychain
    case sessionExpired
    case unexpected

    var message: String {
        switch self {
        case .denied: "Authorization was declined on GitHub."
        case .expired: "The code expired before it was entered. Start again to get a new one."
        case .notConfigured: "GitHub sign-in is not available for this build of Runnir."
        case .network: "GitHub could not be reached. Check the connection and try again."
        case .rateLimited: "GitHub is limiting requests right now. Wait a moment and try again."
        case .keychain: "The sign-in could not be saved to the Keychain. Allow Runnir to use the Keychain and try again."
        case .sessionExpired: "Your GitHub authorization is no longer valid. Sign in again."
        case .unexpected: "GitHub returned an unexpected answer. Try again."
        }
    }
}

enum GitHubConnection: Equatable, Sendable {
    /// Restoring a saved sign-in at launch.
    case restoring
    case signedOut(GitHubSignInProblem?)
    case requestingCode
    /// The user enters `authorization.userCode` at `authorization.verificationURL`.
    case waiting(DeviceAuthorization, slowerPolling: Bool)
    case signedIn(GitHubUser)
    /// A saved sign-in exists but GitHub could not be reached to confirm it.
    case offline
}

/// The app-wide GitHub account: restores a saved token at launch, signs in
/// with the Device Flow, and signs out. Tokens live only in the Keychain and
/// never appear in state, logs or errors.
@MainActor
@Observable
final class GitHubSession {
    private(set) var connection: GitHubConnection = .restoring {
        didSet {
            if case .waiting = connection { return }
            codeCopied = false
            verificationOpensAt = nil
        }
    }
    /// While waiting: the code is on the clipboard.
    private(set) var codeCopied = false
    /// While waiting: when the verification page opens by itself; nil once
    /// it opened.
    private(set) var verificationOpensAt: Date?

    @ObservationIgnored private let deviceFlow: any DeviceFlowServicing
    @ObservationIgnored private let credentials: any CredentialStoring
    @ObservationIgnored private let api: any GitHubService
    @ObservationIgnored private let openURL: @MainActor (URL) -> Void
    @ObservationIgnored private let copyToClipboard: @MainActor (String) -> Void
    @ObservationIgnored private let sleep: @Sendable (Duration) async throws -> Void
    @ObservationIgnored private let clock = ContinuousClock()
    @ObservationIgnored private var signInTask: Task<Void, Never>?
    /// Identifies the current sign-in, so a cancelled one that finishes late
    /// cannot clear the handle of the sign-in that replaced it.
    @ObservationIgnored private var signInID: UUID?
    @ObservationIgnored private let offlineRetryDelays: [Duration]
    @ObservationIgnored private var offlineRetry: Task<Void, Never>?
    /// The renewal in flight: concurrent rejections share it, because a
    /// refresh token works once.
    @ObservationIgnored private var renewal: Task<RenewalOutcome, Never>?
    /// Renews the token a little before it expires.
    @ObservationIgnored private var proactiveRenewal: Task<Void, Never>?
    @ObservationIgnored private var lastRenewal: Date?
    /// Counts sign-ins and sign-outs, so a renewal that finishes after one
    /// does not bring a removed credential back, and a rejection is held
    /// against the token its request carried, not one saved since.
    @ObservationIgnored private(set) var credentialEpoch = 0
    /// Called whenever the usable token appears or goes away.
    @ObservationIgnored var onCredentialChange: (@MainActor () -> Void)?
    /// Asks what a pasted token can do before it is used; the app sets it to
    /// the Core's check. Nil hides signing in with a token.
    @ObservationIgnored var tokenChecker: (@MainActor (String) async -> CoreGitHubTokenCheck)?
    /// Asks the Core how to create a token: the form to open, pre-filled, and
    /// the rights to tick. Nil hides the button and the checklist.
    @ObservationIgnored var tokenSetupLoader: (@MainActor () async -> CoreGitHubTokenSetup?)?

    /// Where a user revokes Runnir's authorization at GitHub.
    static let authorizationsURL = URL(string: "https://github.com/settings/apps/authorizations")!
    static let maxConsecutiveNetworkFailures = 3
    /// How long before the token expires it is renewed.
    static let renewalLeeway: TimeInterval = 600
    /// After a failed renewal that may work later (no network), when to retry.
    static let renewalRetryDelay: Duration = .seconds(60)
    /// A rejection this soon after a renewal comes from the old token.
    static let staleRejectionWindow: TimeInterval = 10
    /// How long the code shows, already copied, before GitHub opens.
    static let verificationDelay: Duration = .seconds(3)

    init(deviceFlow: any DeviceFlowServicing,
         credentials: any CredentialStoring,
         api: any GitHubService,
         openURL: @escaping @MainActor (URL) -> Void,
         copyToClipboard: @escaping @MainActor (String) -> Void = GitHubSession.copyToPasteboard,
         sleep: @escaping @Sendable (Duration) async throws -> Void = { try await Task.sleep(for: $0) },
         offlineRetryDelays: [Duration] = [.seconds(30), .seconds(60), .seconds(120), .seconds(300)]) {
        self.deviceFlow = deviceFlow
        self.credentials = credentials
        self.api = api
        self.openURL = openURL
        self.copyToClipboard = copyToClipboard
        self.sleep = sleep
        self.offlineRetryDelays = offlineRetryDelays
    }

    var user: GitHubUser? {
        if case .signedIn(let user) = connection { return user }
        return nil
    }

    /// The token, only while signed in and confirmed by GitHub.
    func currentToken() async -> String? {
        guard user != nil else { return nil }
        return try? await credentials.token()
    }

    // MARK: Restore

    /// Confirms a saved token with GitHub. A rejected token is deleted; a
    /// network failure keeps it and reports `.offline`.
    func restore() async {
        stopOfflineRetry()
        connection = .restoring
        let token: String?
        do { token = try await credentials.token() } catch {
            connection = .signedOut(.keychain)
            return
        }
        guard token != nil else {
            connection = .signedOut(nil)
            return
        }
        await confirmUser(onRejected: .sessionExpired)
    }

    // MARK: Sign in

    /// Starts the Device Flow: requests a code, copies it to the clipboard,
    /// opens the verification page a moment later and polls until the user
    /// approves, declines or the code expires.
    func signIn() {
        guard signInTask == nil else { return }
        stopOfflineRetry()
        connection = .requestingCode
        let id = UUID()
        signInID = id
        signInTask = Task { [weak self] in
            await self?.runSignIn()
            guard let self, self.signInID == id else { return }
            self.signInTask = nil
            self.signInID = nil
        }
    }

    /// Stops waiting for the browser. Nothing is saved.
    func cancelSignIn() {
        cancelSignInIfRunning()
        connection = .signedOut(nil)
    }

    /// Opens the verification page now: before it opens by itself, or again
    /// for a closed browser tab.
    func openVerificationPage() {
        guard case .waiting(let authorization, _) = connection else { return }
        verificationOpensAt = nil
        openURL(authorization.verificationURL)
    }

    /// Puts the code on the clipboard again.
    func copyCode() {
        guard case .waiting(let authorization, _) = connection else { return }
        copyToClipboard(authorization.userCode)
        codeCopied = true
    }

    static func copyToPasteboard(_ text: String) {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(text, forType: .string)
    }

    private func runSignIn() async {
        let authorization: DeviceAuthorization
        do {
            authorization = try await deviceFlow.requestAuthorization()
        } catch {
            if !Task.isCancelled { connection = .signedOut(Self.problem(for: error)) }
            return
        }
        guard !Task.isCancelled else { return }
        connection = .waiting(authorization, slowerPolling: false)
        // The code goes to the clipboard first and stays on screen a moment,
        // so it is ready to paste when GitHub's page asks for it.
        copyCode()
        verificationOpensAt = Date().addingTimeInterval(Double(Self.verificationDelay.components.seconds))
        do { try await sleep(Self.verificationDelay) } catch { return }
        guard !Task.isCancelled else { return }
        if verificationOpensAt != nil { openVerificationPage() }

        let deadline = clock.now + authorization.expiresIn
        var interval = authorization.interval
        var networkFailures = 0
        while !Task.isCancelled {
            do { try await sleep(interval) } catch { return }
            guard !Task.isCancelled else { return }
            if clock.now >= deadline {
                connection = .signedOut(.expired)
                return
            }
            let answer: DeviceTokenPoll
            do {
                answer = try await deviceFlow.poll(deviceCode: authorization.deviceCode)
                networkFailures = 0
            } catch DeviceFlowError.network {
                // A dropped request is retried at the next interval.
                networkFailures += 1
                if networkFailures >= Self.maxConsecutiveNetworkFailures {
                    connection = .signedOut(.network)
                    return
                }
                continue
            } catch {
                if !Task.isCancelled { connection = .signedOut(Self.problem(for: error)) }
                return
            }
            guard !Task.isCancelled else { return }
            switch answer {
            case .pending:
                continue
            case .slowDown(let requested):
                // RFC 8628: add 5 seconds unless GitHub names the new interval.
                interval = max(requested ?? interval + .seconds(5), interval + .seconds(1))
                connection = .waiting(authorization, slowerPolling: true)
            case .expired:
                connection = .signedOut(.expired)
                return
            case .denied:
                connection = .signedOut(.denied)
                return
            case .authorized(let grant):
                await finishSignIn(grant: grant)
                return
            }
        }
    }

    private func finishSignIn(grant: DeviceTokenGrant) async {
        credentialEpoch += 1
        do {
            try await credentials.saveCredential(grant.credential(now: Date()))
        } catch {
            connection = .signedOut(.keychain)
            return
        }
        await confirmUser(onRejected: .unexpected)
    }

    /// While `.offline`, asks GitHub again after each delay in
    /// `offlineRetryDelays` (the last one repeats) until it answers, so a
    /// launch without network recovers by itself once it is back.
    private func scheduleOfflineRetry() {
        offlineRetry?.cancel()
        let delays = offlineRetryDelays
        guard !delays.isEmpty else { return }
        let sleep = sleep
        offlineRetry = Task { [weak self] in
            var attempt = 0
            while !Task.isCancelled {
                do { try await sleep(delays[min(attempt, delays.count - 1)]) } catch { return }
                guard let self, !Task.isCancelled, self.connection == .offline else { return }
                attempt += 1
                await self.confirmUser(onRejected: .sessionExpired, retryWhenOffline: false)
                guard self.connection == .offline else { return }
            }
        }
    }

    private func stopOfflineRetry() {
        offlineRetry?.cancel()
        offlineRetry = nil
    }

    private func confirmUser(onRejected problem: GitHubSignInProblem, retryWhenOffline: Bool = true,
                             mayRenew: Bool = true) async {
        // The token this asks with is the one saved now. If another is saved
        // (a sign-in, a pasted token, a sign-out) while GitHub answers, that
        // change confirms its own token: this answer, a 401 above all, is
        // about one that is gone, and must not delete the new one.
        let epoch = credentialEpoch
        do {
            let user = try await api.getCurrentUser()
            guard epoch == credentialEpoch else { return }
            connection = .signedIn(user)
            scheduleProactiveRenewal()
            onCredentialChange?()
        } catch GitHubAPIError.authenticationFailed {
            guard epoch == credentialEpoch else { return }
            if mayRenew {
                // An expired token is not a lost sign-in: the refresh token
                // gets a new one, and only its refusal ends the sign-in.
                switch await renew() {
                case .renewed:
                    await confirmUser(onRejected: problem, retryWhenOffline: retryWhenOffline, mayRenew: false)
                    return
                case .unavailable:
                    connection = .offline
                    if retryWhenOffline { scheduleOfflineRetry() }
                    return
                case .keychain:
                    connection = .signedOut(.keychain)
                    return
                case .superseded:
                    return
                case .refused:
                    break
                }
            }
            await forgetCredential()
            connection = .signedOut(problem)
            onCredentialChange?()
        } catch GitHubAPIError.networkUnavailable, GitHubAPIError.rateLimited,
                GitHubAPIError.serverError, GitHubAPIError.invalidResponse {
            guard epoch == credentialEpoch else { return }
            // GitHub is unreachable or failing for now; the saved sign-in stays.
            connection = .offline
            if retryWhenOffline { scheduleOfflineRetry() }
        } catch {
            guard epoch == credentialEpoch else { return }
            connection = .signedOut(.unexpected)
        }
    }

    // MARK: Renewing the token

    private enum RenewalOutcome {
        /// A new token pair is saved.
        case renewed
        /// There is nothing to renew with, or GitHub refused: signing in again is the way on.
        case refused
        /// GitHub could not be reached; the refresh token is still good.
        case unavailable
        case keychain
        /// The user signed in or out meanwhile; nothing was saved.
        case superseded
    }

    private func forgetCredential() async {
        credentialEpoch += 1
        proactiveRenewal?.cancel()
        proactiveRenewal = nil
        try? await credentials.removeToken()
    }

    /// Exchanges the saved refresh token for a new pair and saves both
    /// together. One renewal runs at a time.
    private func renew() async -> RenewalOutcome {
        if let renewal { return await renewal.value }
        let task = Task { await self.performRenewal() }
        renewal = task
        let outcome = await task.value
        renewal = nil
        return outcome
    }

    private func performRenewal() async -> RenewalOutcome {
        let epoch = credentialEpoch
        let current: StoredCredential?
        do { current = try await credentials.credential() } catch { return .unavailable }
        guard let refreshToken = current?.refreshToken else { return .refused }
        if let expires = current?.refreshExpiresAt, expires <= Date() { return .refused }
        let grant: DeviceTokenGrant
        do {
            grant = try await deviceFlow.refresh(refreshToken: refreshToken)
        } catch {
            // Whatever the answer, it is about a credential that may be gone:
            // a refusal must not delete the sign-in that replaced it.
            guard epoch == credentialEpoch else { return .superseded }
            switch error as? DeviceFlowError {
            case .rejected, .notConfigured: return .refused
            default: return .unavailable
            }
        }
        guard epoch == credentialEpoch else { return .superseded }
        do {
            try await credentials.saveCredential(grant.credential(now: Date()))
        } catch {
            return .keychain
        }
        lastRenewal = Date()
        scheduleProactiveRenewal()
        return .renewed
    }

    /// Renews shortly before the saved token expires, so requests rarely meet
    /// a 401. Only a token with a refresh token and an expiry has this.
    private func scheduleProactiveRenewal() {
        proactiveRenewal?.cancel()
        proactiveRenewal = Task { [weak self] in
            guard let self else { return }
            guard let credential = try? await self.credentials.credential(), credential.refreshToken != nil,
                  let expiresAt = credential.expiresAt else { return }
            while !Task.isCancelled {
                let wait = expiresAt.timeIntervalSinceNow - Self.renewalLeeway
                if wait > 0 {
                    do { try await self.sleep(.seconds(wait)) } catch { return }
                }
                guard !Task.isCancelled, self.user != nil else { return }
                switch await self.renew() {
                case .renewed:
                    // `renew` has scheduled the next one.
                    self.onCredentialChange?()
                    return
                case .unavailable:
                    do { try await self.sleep(Self.renewalRetryDelay) } catch { return }
                case .refused, .keychain, .superseded:
                    // The next 401 meets the same answer and ends the sign-in.
                    return
                }
            }
        }
    }

    /// GitHub refused the token on some request: forget it and ask the user
    /// to sign in again.
    /// `epoch` is the `credentialEpoch` the rejected request was made under:
    /// when the credential changed since, the answer is about a token that
    /// is gone and the new one is kept.
    func tokenWasRejected(epoch: Int? = nil) async {
        guard user != nil else { return }
        if let epoch, epoch != credentialEpoch {
            onCredentialChange?()
            return
        }
        if let last = lastRenewal, Date().timeIntervalSince(last) < Self.staleRejectionWindow {
            // The Core asked with the token that was just replaced: it only
            // needs the new one.
            onCredentialChange?()
            return
        }
        switch await renew() {
        case .renewed:
            onCredentialChange?()
        case .unavailable:
            stopOfflineRetry()
            connection = .offline
            scheduleOfflineRetry()
        case .keychain:
            connection = .signedOut(.keychain)
            onCredentialChange?()
        case .superseded:
            break
        case .refused:
            stopOfflineRetry()
            await forgetCredential()
            connection = .signedOut(.sessionExpired)
            onCredentialChange?()
        }
    }

    // MARK: Personal access token

    /// Signs in with a token the user pasted instead of the Device Flow: it
    /// is saved only to the Keychain and confirmed with GitHub like a saved
    /// sign-in. Check it first with `tokenChecker`.
    func useToken(_ token: String) async {
        cancelSignInIfRunning()
        stopOfflineRetry()
        credentialEpoch += 1
        let trimmed = token.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        do {
            try await credentials.saveToken(trimmed)
        } catch {
            connection = .signedOut(.keychain)
            return
        }
        connection = .restoring
        await confirmUser(onRejected: .unexpected)
    }

    // MARK: Sign out

    /// Deletes the local token. Authorization at GitHub stays until the user
    /// revokes it at `authorizationsURL`: revoking from the app would need a
    /// client secret, which the app does not have.
    func signOut() async {
        cancelSignInIfRunning()
        stopOfflineRetry()
        credentialEpoch += 1
        proactiveRenewal?.cancel()
        proactiveRenewal = nil
        do {
            try await credentials.removeToken()
            connection = .signedOut(nil)
        } catch {
            connection = .signedOut(.keychain)
        }
        onCredentialChange?()
    }

    private func cancelSignInIfRunning() {
        signInTask?.cancel()
        signInTask = nil
        signInID = nil
    }

    static func problem(for error: any Error) -> GitHubSignInProblem {
        switch error as? DeviceFlowError {
        case .notConfigured: .notConfigured
        case .network: .network
        case .rateLimited: .rateLimited
        default: .unexpected
        }
    }
}
