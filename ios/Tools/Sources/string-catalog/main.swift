// string-catalog <locales directory> <currency-digits.json> <catalog directory> <CurrencyDigits.swift>
//
// Turns the shared messages (locales/<lang>/web.json, then app.json for the native apps, which wins) into the String Catalogs
// Xcode reads, and the server's ISO 4217 table into Swift. Xcode makes a typed symbol of every message:
// "home.upcoming.in" with {days} is `.homeUpcomingIn(days:)`. Keys starting with "InfoPlist." go to InfoPlist.xcstrings,
// those starting with "Siri." (phrases separated by ";", with {app} for the name of the app) to AppShortcuts.xcstrings.
//
// The languages are those of languages.json. A text a language does not have yet is in English, marked "needs review".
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
            // a catalog has no exact cases: "=1" is the nearest, and right in English and French
            branches.append((["=0": "zero", "=1": "one"][category] ?? category, try parse(insideBraces: true)))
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

/// A message as a localization of the catalog. `order` is the English order of the arguments: the symbol's parameters.
func localization(_ message: String, order: [(name: String, isCount: Bool)], isTranslated: Bool = true) throws -> JSON {
    var parser = Parser(message)
    let parts = try parser.parse()
    func unit(_ value: String) -> JSON { ["stringUnit": ["state": isTranslated ? "translated" : "needs_review", "value": value]] }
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
    // the catalog knows a plural by its argument: a second one would replace the first
    let names = parts.compactMap { if case .plural(let name, _) = $0 { name } else { nil } }
    guard Set(names).count == names.count else { throw Unsupported(what: "two plurals of one number: write a whole sentence for each form") }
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
let source = "en"
/// The texts of a file, none when the language does not have it yet.
func texts(_ language: String, _ file: String) throws -> [String: String] {
    let url = locales.appending(path: "\(language)/\(file)")
    return FileManager.default.fileExists(atPath: url.path) ? try object(url, as: [String: String].self) : [:]
}
let appKeys = Set(try texts(source, "app.json").keys)
var messages: [String: [String: String]] = [:]
for language in languages {
    let app = try texts(language, "app.json")
    // where the apps have their own English text, the web app's translation is not a translation of it
    messages[language] = try texts(language, "web.json").filter { !appKeys.contains($0.key) }.merging(app) { $1 }
}
var failed = false
var strings: JSON = [:]
var infoPlist: JSON = [:]
/// Two keys with one symbol: the API's error code keeps it ("error.not_found", not "error.notFound"), then the text of the apps.
func symbol(_ key: String) -> String { key.filter { $0.isLetter || $0.isNumber }.lowercased() }
let taken = Dictionary(grouping: messages[source]!.keys.sorted(), by: symbol).mapValues { keys in
    keys.first { $0.contains("_") } ?? keys.first(where: appKeys.contains) ?? keys[0]
}

/// What is said to Siri: the catalog's key is the first English phrase, as written in AppShortcuts.swift.
var siri: JSON = [:]
func phrases(_ message: String) -> [String] {
    message.split(separator: ";").map { $0.trimmingCharacters(in: .whitespaces).replacingOccurrences(of: "{app}", with: "${applicationName}") }
}

for (key, english) in messages[source]! {
    if key.hasPrefix("Siri.") {
        var localizations: JSON = [:]
        for language in languages {
            let message = messages[language]![key]
            localizations[language] = ["stringSet": ["state": message == nil ? "needs_review" : "translated", "values": phrases(message ?? english)]]
        }
        siri[phrases(english)[0]] = ["extractionState": "manual", "localizations": localizations]
        continue
    }
    guard taken[symbol(key)] == key else {
        print("skipped \(key): same symbol as \(taken[symbol(key)]!)")
        continue
    }
    do {
        var parser = Parser(english)
        let order = arguments(try parser.parse())
        var localizations: JSON = [:]
        localizations[source] = try localization(english, order: order)
        for language in languages where language != source {
            if let message = messages[language]![key] {
                do {
                    localizations[language] = try localization(message, order: order)
                    continue
                } catch let error as Unsupported {
                    print("\(language): \(key): \(error.what)")
                    failed = true
                }
            }
            localizations[language] = try localization(english, order: order, isTranslated: false)
        }
        let entry: JSON = ["extractionState": "manual", "localizations": localizations]
        if key.hasPrefix("InfoPlist.") { infoPlist[String(key.dropFirst("InfoPlist.".count))] = entry } else { strings[key] = entry }
    } catch let error as Unsupported {
        // a few messages of the web app: the apps spell these sentences out in app.json
        print("skipped \(key): \(error.what)")
    }
}
for language in languages {
    let missing = messages[source]!.keys.filter { messages[language]![$0] == nil }
    if !missing.isEmpty { print("\(language): \(missing.count) texts in English for now") }
}

func write(_ strings: JSON, to name: String) throws {
    let catalog: JSON = ["sourceLanguage": source, "strings": strings, "version": "1.0"]
    try JSONSerialization.data(withJSONObject: catalog, options: [.prettyPrinted, .sortedKeys, .withoutEscapingSlashes])
        .write(to: URL(filePath: paths[3]).appending(path: name))
}
try write(strings, to: "Localizable.xcstrings")
try write(infoPlist, to: "InfoPlist.xcstrings")
try write(siri, to: "../Budgestify/App/AppShortcuts.xcstrings")

let digits = try object(URL(filePath: paths[2]), as: [String: Int].self)
let table = digits.sorted { $0.key < $1.key }.map { "    \"\($0.key)\": \($0.value)," }.joined(separator: "\n")
try """
// Generated by `make generate-ios` from the server's ISO 4217 table: do not edit.
let currencyDigits: [String: Int] = [
\(table)
]

""".write(toFile: paths[4], atomically: true, encoding: .utf8)
exit(failed ? 1 : 0)
