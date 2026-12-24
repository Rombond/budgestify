// prepare-spec <openapi.yaml> <output.yaml>
//
// Rewrites api/openapi.yaml into what swift-openapi-generator needs to make a client that lasts:
// - `additionalProperties: false` goes away: the server checks what it receives, but an installed app must keep reading the
//   answers of a newer server that added a field;
// - `allOf: [X]`, written to give X a description, is X: the generator would wrap it in a type of its own;
// - "X or null" (`oneOf: [X, {type: 'null'}]`, `type: [string, 'null']`) becomes an optional X, which the generator knows.
import Foundation
import Yams

func isNull(_ node: Node) -> Bool { node.mapping?["type"]?.string == "null" }

/// The schema without its "or null", and whether it had one.
func withoutNull(_ node: Node) -> (Node, Bool) {
    guard var map = node.mapping else { return (node, false) }
    if let choices = map["oneOf"]?.sequence, choices.contains(where: isNull) {
        let others = choices.filter { !isNull($0) }
        guard others.count == 1 else { fatalError("oneOf with null and \(others.count) other schemas: not handled") }
        return (others[0], true)
    }
    if let types = map["type"]?.sequence, types.contains(where: { $0.string == "null" }) {
        let others = types.filter { $0.string != "null" }
        guard others.count == 1 else { fatalError("type with null and \(others.count) other types: not handled") }
        map["type"] = others[0]
        return (.mapping(map), true)
    }
    return (node, false)
}

func prepare(_ node: Node) -> Node {
    if let sequence = node.sequence {
        return .sequence(.init(sequence.map(prepare), sequence.tag, sequence.style))
    }
    guard var map = node.mapping else { return node }
    if let schemas = map["allOf"]?.sequence, schemas.count == 1, let only = schemas.first { return prepare(only) }
    if map["additionalProperties"]?.bool == false { map["additionalProperties"] = nil }
    if var properties = map["properties"]?.mapping {
        var optional: Set<String> = []
        for (key, value) in properties {
            let (schema, wasNullable) = withoutNull(value)
            properties[key] = schema
            if wasNullable, let name = key.string { optional.insert(name) }
        }
        map["properties"] = .mapping(properties)
        if let required = map["required"]?.sequence {
            let left = required.filter { !optional.contains($0.string ?? "") }
            map["required"] = left.isEmpty ? nil : .sequence(.init(Array(left), required.tag, required.style))
        }
    }
    for (key, value) in map { map[key] = prepare(value) }
    return .mapping(map)
}

let arguments = CommandLine.arguments
guard arguments.count == 3 else { fatalError("usage: prepare-spec <openapi.yaml> <output.yaml>") }
let source = try String(contentsOfFile: arguments[1], encoding: .utf8)
guard let root = try Yams.compose(yaml: source) else { fatalError("empty spec") }
try Yams.serialize(node: prepare(root), width: -1, allowUnicode: true)
    .write(toFile: arguments[2], atomically: true, encoding: .utf8)
