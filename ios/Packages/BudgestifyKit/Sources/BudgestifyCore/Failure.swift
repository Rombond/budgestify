import BudgestifyAPI
import Foundation
import OpenAPIRuntime

/// The server understood the request and said no, with a stable code (`Error` in the API).
public struct APIRefusal: Hashable, Sendable, Codable {
    public let status: Int
    public let code: String
    public let reason: String?
    /// Seconds to wait, with `rate_limited`.
    public let retryAfter: Int?

    public init(status: Int, code: String, reason: String? = nil, retryAfter: Int? = nil) {
        self.status = status
        self.code = code
        self.reason = reason
        self.retryAfter = retryAfter
    }
}

/// Why a call did not give what was asked.
public enum Failure: Error, Hashable, Sendable {
    case refused(APIRefusal)
    /// The token is over: back to sign-in.
    case sessionEnded
    /// No answer from the server: no network, or the server is down.
    case unreachable
    case unexpected

    /// What a screen shows for an error, or nil when the screen itself gave up waiting.
    public init?(_ error: any Error) {
        switch error {
        case let failure as Failure: self = failure
        case let error as ClientError: self.init(error.underlyingError)
        case is CancellationError: return nil
        case let error as URLError where error.code == .cancelled: return nil
        case is URLError: self = .unreachable
        default: self = .unexpected
        }
    }

    /// Runs a call and throws a plain `Failure` instead of the client's wrapping.
    public static func unwrapping<T: Sendable>(_ call: () async throws -> T) async throws -> T {
        do { return try await call() } catch { throw Failure(error) ?? CancellationError() as any Error }
    }
}
