import BudgestifyAPI
import Foundation
import HTTPTypes
import OpenAPIRuntime
import OpenAPIURLSession

/// Around every call: sends the token, turns refusals into `Failure`, and answers from the last known data when the server does not.
struct ServerMiddleware: ClientMiddleware {
    var token: String?
    var cache: AnswerCache?
    /// The server refused the token.
    var onSessionEnded: @Sendable () async -> Void = {}
    /// Whether the data on screen comes from the server (nil) or is the last known, and since when.
    var onAnswer: @Sendable (_ offlineSince: Date?) async -> Void = { _ in }

    func intercept(
        _ request: HTTPRequest, body: HTTPBody?, baseURL: URL, operationID: String,
        next: @concurrent @Sendable (HTTPRequest, HTTPBody?, URL) async throws -> (HTTPResponse, HTTPBody?)
    ) async throws -> (HTTPResponse, HTTPBody?) {
        var request = request
        if let token { request.headerFields[.authorization] = "Bearer \(token)" }
        let path = request.method == .get ? request.path : nil
        do {
            let (response, body) = try await next(request, body, baseURL)
            guard response.status.kind == .successful else { throw try await failure(response, body) }
            guard let path, let cache, let body else { return (response, body) }
            let data = try await Data(collecting: body, upTo: .max)
            cache.save(data, for: path)
            await onAnswer(nil)
            return (response, HTTPBody(data))
        } catch {
            if token != nil, Failure(error) == .sessionEnded { await onSessionEnded() }
            guard Failure(error) == .unreachable, let path, let known = cache?.read(path) else { throw error }
            await onAnswer(known.date)
            return (HTTPResponse(status: .ok, headerFields: [.contentType: "application/json"]), HTTPBody(known.body))
        }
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
