// string-catalog <locales directory> <currency-digits.json> <catalog directory> <CurrencyDigits.swift>
//
// Turns the shared messages (locales/<lang>/web.json, then app.json for the native apps, which wins) into the String Catalogs
// Xcode reads, and the server's ISO 4217 table into Swift. Xcode makes a typed symbol of every message:
// "home.upcoming.in" with {days} is `.homeUpcomingIn(days:)`. Keys starting with "InfoPlist." go to InfoPlist.xcstrings.
import Foundation

// MARK: ICU MessageFormat: literals, {arg}, {arg, number} and {arg, plural, …}

indirect enum Part {
    case text(String)
    case argument(String)
    case plural(String, [(category: String, message: [Part])])
    case pound
}

struct Unsupported: Error { let what: String }

struct Parser {
    private let characters: [Character]
    private var index = 0

    init(_ message: String) { characters = Array(message) }

    mutating func parse(insideBraces: Bool = false) throws -> [Part] {
        var parts: [Part] = []
        var text = ""
        func flush() {
            if !text.isEmpty {
                parts.append(.text(text))
                text = ""
            }
        }
        while index < characters.count {
            let c = characters[index]
            if c == "}" && insideBraces { break }
            index += 1
            switch c {
            case "{":
                flush()
                parts.append(try argument())
            case "#" where insideBraces:
                flush()
                parts.append(.pound)
            default: text.append(c)
            }
        }
        flush()
        return parts
    }

    private mutating func word() -> String {
        while index < characters.count, characters[index].isWhitespace { index += 1 }
        var word = ""
        while index < characters.count, !characters[index].isWhitespace, !"{},".contains(characters[index]) {
            word.append(characters[index])
            index += 1
        }
        while index < characters.count, characters[index].isWhitespace { index += 1 }
        return word
    }

    private mutating func take(_ c: Character) throws {
        guard index < characters.count, characters[index] == c else { throw Unsupported(what: "expected \(c) at \(index)") }
        index += 1
    }

    private mutating func argument() throws -> Part {
        let name = word()
        if characters[index] == "}" {
            index += 1
            return .argument(name)
        }
        try take(",")
        let type = word()
        if type == "number", characters[index] == "}" {
            index += 1
            return .argument(name)
        }
        guard type == "plural" else { throw Unsupported(what: type) }
        try take(",")
        var branches: [(String, [Part])] = []
        while true {
            let category = word()
            if category.isEmpty { break }
            try take("{")
            branches.append((category == "=0" ? "zero" : category, try parse(insideBraces: true)))
            try take("}")
        }
        try take("}")
        return .plural(name, branches)
    }
}

// MARK: String Catalog

typealias JSON = [String: Any]

func arguments(_ parts: [Part]) -> [(name: String, isCount: Bool)] {
    var found: [(name: String, isCount: Bool)] = []
    func walk(_ parts: [Part]) {
        for part in parts {
            switch part {
            case .argument(let name): if !found.contains(where: { $0.name == name }) { found.append((name, false)) }
            case .plural(let name, let branches):
                if let i = found.firstIndex(where: { $0.name == name }) { found[i].isCount = true } else { found.append((name, true)) }
                branches.forEach { walk($0.message) }
            case .text, .pound: break
            }
        }
    }
    walk(parts)
    return found
}

func unit(_ value: String) -> JSON { ["stringUnit": ["state": "translated", "value": value]] }

/// A message as a localization of the catalog. `order` is the English order of the arguments: the symbol's parameters.
func localization(_ parts: [Part], order: [(name: String, isCount: Bool)]) throws -> JSON {
    func specifier(_ name: String) throws -> String {
        guard let i = order.firstIndex(where: { $0.name == name }) else { throw Unsupported(what: "argument \(name)") }
        return "%\(i + 1)$(\(name))\(order[i].isCount ? "lld" : "@")"
    }
    func render(_ parts: [Part], pound: String?) throws -> String {
        try parts.map { part in
            switch part {
            case .text(let text): order.isEmpty ? text : text.replacingOccurrences(of: "%", with: "%%")
            case .argument(let name): try specifier(name)
            case .pound: pound ?? "#"
            case .plural(let name, _): "%#@\(name)@"
            }
        }.joined()
    }
    let plurals = parts.compactMap { if case .plural(let name, let branches) = $0 { (name, branches) } else { nil } }
    // one plural: each variation is the whole sentence, as translators prefer
    if plurals.count == 1, let (name, branches) = plurals.first {
        // the catalog refuses a plural that does not show its number ("days" alone)
        let showsCount = branches.flatMap(\.message).contains { if case .pound = $0 { true } else { false } }
        guard showsCount else { throw Unsupported(what: "plural without its number") }
        var variations: JSON = [:]
        for branch in branches {
            let whole = parts.flatMap { part -> [Part] in if case .plural = part { branch.message } else { [part] } }
            variations[branch.category] = unit(try render(whole, pound: try specifier(name)))
        }
        return ["variations": ["plural": variations]]
    }
    var result = unit(try render(parts, pound: nil))
    if !plurals.isEmpty {
        var substitutions: JSON = [:]
        for (name, branches) in plurals {
            var variations: JSON = [:]
            for branch in branches { variations[branch.category] = unit(try render(branch.message, pound: "%arg")) }
            substitutions[name] = [
                "argNum": order.firstIndex { $0.name == name }! + 1, "formatSpecifier": "lld",
                "variations": ["plural": variations],
            ]
        }
        result["substitutions"] = substitutions
    }
    return result
}

// MARK: Main

let paths = CommandLine.arguments
guard paths.count == 5 else { fatalError("usage: string-catalog <locales> <currency-digits.json> <catalogs> <CurrencyDigits.swift>") }
let locales = URL(filePath: paths[1])

func object<T>(_ url: URL, as type: T.Type) throws -> T { try JSONSerialization.jsonObject(with: Data(contentsOf: url)) as! T }

let languages = try object(locales.appending(path: "languages.json"), as: [[String: String]].self).map { $0["code"]! }
var messages: [String: [String: String]] = [:]
for language in languages {
    let folder = locales.appending(path: language)
    messages[language] = try object(folder.appending(path: "web.json"), as: [String: String].self)
        .merging(object(folder.appending(path: "app.json"), as: [String: String].self)) { $1 }
}
let source = "en"
var failed = false
var strings: JSON = [:]
var infoPlist: JSON = [:]
/// Two keys with one symbol ("error.not_found" and "error.notFound"): the API's error code keeps it.
func symbol(_ key: String) -> String { key.filter { $0.isLetter || $0.isNumber }.lowercased() }
let taken = Dictionary(grouping: messages[source]!.keys, by: symbol).mapValues { $0.max { !$0.contains("_") && $1.contains("_") }! }

for (key, english) in messages[source]! {
    guard taken[symbol(key)] == key else {
        print("skipped \(key): same symbol as \(taken[symbol(key)]!)")
        continue
    }
    do {
        var parser = Parser(english)
        let order = arguments(try parser.parse())
        var localizations: JSON = [:]
        for language in languages {
            guard let message = messages[language]![key] else { continue }
            var parser = Parser(message)
            localizations[language] = try localization(parser.parse(), order: order)
        }
        let entry: JSON = ["extractionState": "manual", "localizations": localizations]
        if key.hasPrefix("InfoPlist.") { infoPlist[String(key.dropFirst("InfoPlist.".count))] = entry } else { strings[key] = entry }
    } catch let error as Unsupported {
        // a few messages of the web app: the apps spell these sentences out in app.json
        print("skipped \(key): \(error.what)")
    }
}
let app = try languages.map { ($0, try object(locales.appending(path: "\($0)/app.json"), as: [String: String].self)) }
for (language, texts) in app {
    for key in app[0].1.keys where texts[key] == nil {
        print("\(language): missing \(key)")
        failed = true
    }
    for key in texts.keys where messages[source]![key] == nil {
        print("\(language): unknown \(key)")
        failed = true
    }
}

func write(_ strings: JSON, to name: String) throws {
    let catalog: JSON = ["sourceLanguage": source, "strings": strings, "version": "1.0"]
    try JSONSerialization.data(withJSONObject: catalog, options: [.prettyPrinted, .sortedKeys, .withoutEscapingSlashes])
        .write(to: URL(filePath: paths[3]).appending(path: name))
}
try write(strings, to: "Localizable.xcstrings")
try write(infoPlist, to: "InfoPlist.xcstrings")

let digits = try object(URL(filePath: paths[2]), as: [String: Int].self)
let table = digits.sorted { $0.key < $1.key }.map { "    \"\($0.key)\": \($0.value)," }.joined(separator: "\n")
try """
// Generated by `make generate-ios` from the server's ISO 4217 table: do not edit.
let currencyDigits: [String: Int] = [
\(table)
]

""".write(toFile: paths[4], atomically: true, encoding: .utf8)
exit(failed ? 1 : 0)
