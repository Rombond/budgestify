import BudgestifyAPI
import Foundation
import HTTPTypes
import OpenAPIRuntime
import OpenAPIURLSession
import Synchronization

/// Around every call: sends the token, turns refusals into `Failure`, and answers from the last known data when the server does not.
struct ServerMiddleware: ClientMiddleware {
    var token: String?
    /// What readings need; without it, nothing is kept.
    var readings: Readings?
    /// The server refused the token.
    var onSessionEnded: @Sendable () async -> Void = {}
    /// An answer came after the last known one was shown, and differs from it.
    var onLateAnswer: @Sendable () async -> Void = {}
    /// Whether the data on screen comes from the server (nil) or is the last known, and since when.
    var onAnswer: @Sendable (_ offlineSince: Date?) async -> Void = { _ in }

    struct Readings {
        let cache: AnswerCache
        let patience: Patience
        /// Called directly: a reading may last longer than the call that started it, which `next` cannot.
        let transport: any ClientTransport
    }

    func intercept(
        _ request: HTTPRequest, body: HTTPBody?, baseURL: URL, operationID: String,
        next: @concurrent @Sendable (HTTPRequest, HTTPBody?, URL) async throws -> (HTTPResponse, HTTPBody?)
    ) async throws -> (HTTPResponse, HTTPBody?) {
        var request = request
        if let token { request.headerFields[.authorization] = "Bearer \(token)" }
        guard request.method == .get, let path = request.path, let readings else {
            do {
                let (response, body) = try await next(request, body, baseURL)
                guard response.status.kind == .successful else { throw try await failure(response, body) }
                if request.method != .get { readings?.patience.wrote() }
                return (response, body)
            } catch {
                if token != nil, Failure(error) == .sessionEnded { await onSessionEnded() }
                throw error
            }
        }
        let (cache, patience) = (readings.cache, readings.patience)
        // on its own: an answer that comes after the last known one was shown is kept for the next reading
        let call = Task { [request] in
            let start = Date.now
            let (response, body) = try await readings.transport.send(request, body: nil, baseURL: baseURL, operationID: operationID)
            guard response.status.kind == .successful else {
                let failure = try await failure(response, body)
                if failure == .sessionEnded { await onSessionEnded() }
                throw failure
            }
            let data = if let body { try await Data(collecting: body, upTo: .max) } else { Data() }
            try Task.checkCancellation()
            cache.save(data, for: path, askedAt: start)
            patience.restore()
            return (response, data)
        }
        return try await withTaskCancellationHandler {
            if await !patience.isEnough(for: call), let known = cache.read(path), patience.trusts(known.date) {
                let shown = await answer(known)
                Task {
                    guard let (_, data) = try? await call.value else { return }
                    await onAnswer(nil)
                    if data != known.body { await onLateAnswer() }
                }
                return shown
            }
            do {
                let (response, data) = try await call.value
                await onAnswer(nil)
                return (response, HTTPBody(data))
            } catch {
                guard Failure(error) == .unreachable, let known = cache.read(path) else { throw error }
                return await answer(known)
            }
        } onCancel: {
            call.cancel()
        }
    }

    private func answer(_ known: AnswerCache.Answer) async -> (HTTPResponse, HTTPBody?) {
        await onAnswer(known.date)
        return (HTTPResponse(status: .ok, headerFields: [.contentType: "application/json"]), HTTPBody(known.body))
    }

    private func failure(_ response: HTTPResponse, _ body: HTTPBody?) async throws -> Failure {
        let status = response.status.code
        let data = if let body { try await Data(collecting: body, upTo: 1 << 20) } else { Data() }
        guard let error = try? JSONDecoder().decode(Components.Schemas._Error.self, from: data) else {
            // not Budgestify's answer: the proxy in front of a server that is down, or something else at this address
            return status >= 500 ? .unreachable : .unexpected
        }
        if token != nil, status == 401, error.code == "unauthorized" { return .sessionEnded }
        return .refused(
            APIRefusal(
                status: status, code: error.code, reason: error.reason?.rawValue,
                retryAfter: response.headerFields[.retryAfter].flatMap { Int($0) }))
    }
}

/// How long to wait for a server that may never answer: away from home, its address often leads nowhere and nothing says so.
/// Once it was too long, the next readings wait less, for a while: a screen makes several.
final class Patience: Sendable {
    private let limit: Duration
    private let lostAt = Mutex<ContinuousClock.Instant?>(nil)
    private let wroteAt = Mutex(Date.distantPast)

    init(_ limit: Duration) { self.limit = limit }

    func restore() { lostAt.withLock { $0 = nil } }

    func wrote() {
        restore()
        wroteAt.withLock { $0 = .now }
    }

    /// An answer from before a write would undo it on screen: the server is worth waiting for.
    func trusts(_ date: Date) -> Bool { wroteAt.withLock { $0 < date } }

    /// Whether the call ended in time, well or not.
    func isEnough<Value: Sendable>(for call: Task<Value, any Error>) async -> Bool {
        let isShort = lostAt.withLock { $0.map { $0.duration(to: .now) < .seconds(30) } ?? false }
        let (ends, end) = AsyncStream.makeStream(of: Bool.self)
        let wait = Task {
            _ = await call.result
            end.yield(true)
        }
        let timer = Task { [limit] in
            try await Task.sleep(for: isShort ? limit / 5 : limit)
            end.yield(false)
        }
        defer {
            wait.cancel()
            timer.cancel()
        }
        // nothing comes when the reading was given up: the call says so itself
        for await isInTime in ends {
            if !isInTime, !isShort { lostAt.withLock { $0 = .now } }
            return isInTime
        }
        return true
    }
}

/// The network. No cookie, no cache of its own, and the token never follows a redirect to another server.
public struct ServerTransport: ClientTransport {
    private let transport: URLSessionTransport

    public init() {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.httpShouldSetCookies = false
        configuration.httpCookieAcceptPolicy = .never
        configuration.urlCache = nil
        configuration.timeoutIntervalForRequest = 20
        let session = URLSession(configuration: configuration, delegate: RedirectGuard(), delegateQueue: nil)
        transport = URLSessionTransport(configuration: .init(session: session))
    }

    public func send(_ request: HTTPRequest, body: HTTPBody?, baseURL: URL, operationID: String) async throws -> (HTTPResponse, HTTPBody?) {
        try await transport.send(request, body: body, baseURL: baseURL, operationID: operationID)
    }

    private final class RedirectGuard: NSObject, URLSessionTaskDelegate {
        // with a completion handler: the Swift 6.4 compiler crashes on the async form with NonisolatedNonsendingByDefault
        func urlSession(
            _ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
            newRequest request: URLRequest, completionHandler: @escaping @Sendable (URLRequest?) -> Void
        ) {
            let (from, to) = (task.originalRequest?.url, request.url)
            let isSameServer = from?.scheme == to?.scheme && from?.host() == to?.host() && from?.port == to?.port
            completionHandler(isSameServer ? request : nil)
        }
    }
}
