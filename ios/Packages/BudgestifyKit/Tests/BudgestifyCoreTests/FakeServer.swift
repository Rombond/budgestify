import BudgestifyCore
import Foundation
import HTTPTypes
import OpenAPIRuntime
import Synchronization

/// Stands where the network is: answers each operation with a status and a JSON body, or does not answer.
final class FakeServer: ClientTransport {
    struct Call: Sendable {
        let operation: String
        let baseURL: URL
        let request: HTTPRequest
        let body: String
        func header(_ name: String) -> String? { request.headerFields[HTTPField.Name(name)!] }
    }
    enum Answer: Sendable {
        case json(Int, String)
        case html(Int)
        case none
        /// Gives the next answer only after that long.
        case after(Duration)
    }

    private let state = Mutex<(calls: [Call], answers: [String: [Answer]])>(([], [:]))
    var calls: [Call] { state.withLock { $0.calls } }

    /// The next answers of an operation; the last one is given again.
    func answer(_ operation: String, _ answers: Answer...) { state.withLock { $0.answers[operation] = answers } }

    func send(_ request: HTTPRequest, body: HTTPBody?, baseURL: URL, operationID: String) async throws -> (HTTPResponse, HTTPBody?) {
        let text = if let body { try await String(collecting: body, upTo: .max) } else { "" }
        let answer = state.withLock { state in
            state.calls.append(Call(operation: operationID, baseURL: baseURL, request: request, body: text))
            let answers = state.answers[operationID] ?? [.none]
            if answers.count > 1 { state.answers[operationID]!.removeFirst() }
            return answers[0]
        }
        switch answer {
        case .after(let delay):
            try await Task.sleep(for: delay)
            return try await send(request, body: body, baseURL: baseURL, operationID: operationID)
        case .json(let status, let json):
            return (HTTPResponse(status: .init(code: status), headerFields: [.contentType: "application/json"]), HTTPBody(json))
        case .html(let status):
            return (HTTPResponse(status: .init(code: status), headerFields: [.contentType: "text/html"]), HTTPBody("<html>"))
        case .none:
            throw URLError(.notConnectedToInternet)
        }
    }
}

final class MemoryVault: CredentialVault {
    private let stored = Mutex<Credentials?>(nil)
    func read() -> Credentials? { stored.withLock { $0 } }
    func save(_ credentials: Credentials) { stored.withLock { $0 = credentials } }
    func delete() { stored.withLock { $0 = nil } }
}

enum Sample {
    static func user(_ id: String = "u1") -> String {
        #"{"id":"\#(id)","login":"camille","displayName":"Camille","locale":"fr","isAdmin":true,"hasPassword":true}"#
    }
    static func session(_ token: String, user id: String = "u1") -> String { #"{"token":"\#(token)","user":\#(user(id))}"# }
    static func error(_ code: String) -> String { #"{"code":"\#(code)","message":"no"}"# }
    static let transaction = """
        {"id":"t1","accountId":"a1","amount":{"minor":"-5800","currency":"CAD"},"date":"2026-12-22","description":"Café du Coin",
         "shared":false,"note":"","tags":[],"createdAt":"2026-12-22T10:00:00Z","updatedAt":"2026-12-22T10:00:00Z","fromANewerServer":1}
        """
}

func temporaryFolder() -> URL {
    let url = URL.temporaryDirectory.appending(path: UUID().uuidString)
    try! FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
    return url
}
