import Foundation

/// An amount in integer minor units of an ISO 4217 currency (ADR 0001). All arithmetic on amounts is in this file.
public struct Money: Hashable, Sendable {
    public let minor: Int64
    public let currency: String

    public init(minor: Int64, currency: String) {
        self.minor = minor
        self.currency = currency
    }
}

// MARK: - Currencies

extension Money {
    /// The decimals of a currency the server knows, from its table: CLDR (so `Locale`) differs for some, such as HUF.
    public static func digits(of currency: String) -> Int? { currencyDigits[currency] }

    /// Every currency the server accepts.
    public static let currencies: [String] = currencyDigits.keys.sorted()

    private var digits: Int { currencyDigits[currency] ?? 2 }

    /// Exact: a `Decimal` holds 38 digits, an `Int64` has 19.
    private var decimal: Decimal { Decimal(sign: .plus, exponent: -digits, significand: Decimal(minor)) }
}

// MARK: - Arithmetic

extension Money {
    public var isZero: Bool { minor == 0 }
    public var isNegative: Bool { minor < 0 }
    public var negated: Money { Money(minor: minor == .min ? .max : -minor, currency: currency) }
    public var magnitude: Money { isNegative ? negated : self }

    /// The sum, or nil when there is nothing to add, the currencies differ, or it does not fit.
    public static func sum(_ amounts: some Sequence<Money>) -> Money? {
        var total: Money?
        for amount in amounts {
            guard let current = total else {
                total = amount
                continue
            }
            let (minor, overflow) = current.minor.addingReportingOverflow(amount.minor)
            guard current.currency == amount.currency, !overflow else { return nil }
            total = Money(minor: minor, currency: current.currency)
        }
        return total
    }

    /// The amount spread over `count` (what is left per day), rounded toward zero so that it is never more than there is.
    public func divided(by count: Int) -> Money? {
        count > 0 ? Money(minor: minor / Int64(count), currency: currency) : nil
    }

    /// How big this is beside another amount, for the length of a bar or a point of a chart only: never turned back into an amount.
    public func ratio(to whole: Money) -> Double {
        whole.minor == 0 || whole.currency != currency ? 0 : Double(minor) / Double(whole.minor)
    }

    /// The exchange rate that turns this amount into the one received, as the API takes it: "0.7416".
    public func rate(to received: Money) -> String? {
        guard minor > 0, received.minor > 0 else { return nil }
        var exact = received.decimal / decimal
        var rounded = Decimal()
        NSDecimalRound(&rounded, &exact, 15, .plain)
        return NSDecimalNumber(decimal: rounded).description(withLocale: Locale(identifier: "en_US_POSIX"))
    }

    /// The amount received for this one at an exchange rate, to the nearest minor unit.
    public func converted(at rate: String, to currency: String) -> Money? {
        guard let rate = Decimal(string: rate, locale: Locale(identifier: "en_US_POSIX")), let digits = Self.digits(of: currency) else { return nil }
        var exact = decimal * rate
        var rounded = Decimal()
        NSDecimalRound(&rounded, &exact, digits, .plain)
        return Int64(exactly: NSDecimalNumber(decimal: rounded).multiplying(byPowerOf10: Int16(digits))).map { Money(minor: $0, currency: currency) }
    }

    /// Where the amount stands on the axis of a chart: for drawing only, never turned back into an amount.
    public var plotted: Double { NSDecimalNumber(decimal: decimal).doubleValue }
}

// MARK: - Text

extension Money {
    public enum SignDisplay: Sendable {
        /// "−58,00 $" and "1 985,00 $".
        case negative
        /// "−58,00 $" and "+1 985,00 $", nothing on zero.
        case always
        /// "58,00 $" for both.
        case never
    }

    public func formatted(sign: SignDisplay = .negative, locale: Locale = .autoupdatingCurrent) -> String {
        let style = Decimal.FormatStyle.Currency(code: currency, locale: locale)
            .precision(.fractionLength(digits))
            // not the narrow symbol: "$" alone for two currencies
            .presentation(.standard)
        return switch sign {
        case .negative: decimal.formatted(style)
        case .always: decimal.formatted(style.sign(strategy: .always(showZero: false)))
        case .never: decimal.formatted(style.sign(strategy: .never))
        }
    }

    /// The amount as a person would type it: no symbol, no grouping.
    public func fieldText(locale: Locale = .autoupdatingCurrent) -> String {
        let text = String(minor.magnitude)
        let padded = String(repeating: "0", count: max(0, digits + 1 - text.count)) + text
        let whole = padded.dropLast(digits)
        let sign = isNegative ? "-" : ""
        return digits == 0 ? sign + whole : sign + whole + (locale.decimalSeparator ?? ".") + padded.suffix(digits)
    }

    /// Reads a typed amount: "12", "12.5", "1 234,56", "1,234.56", "-3.10". The same rules as the web app: spaces are grouping;
    /// with both "." and "," the last one is the decimal separator; a lone one is decimal too, except that "1,234" in a currency
    /// of 3 decimals is read as the language does. Nil when it is not an amount of this currency.
    public init?(typed text: String, currency: String, locale: Locale = .autoupdatingCurrent) {
        guard let digits = currencyDigits[currency] else { return nil }
        var body = text.filter { !$0.isWhitespace }[...]
        var isNegative = false
        if let first = body.first, "+-−".contains(first) {
            isNegative = first != "+"
            body = body.dropFirst()
        }
        func isDigits(_ text: Substring) -> Bool { text.allSatisfy { $0.isASCII && $0.isNumber } }
        guard body.allSatisfy({ ".,".contains($0) || ($0.isASCII && $0.isNumber) }) else { return nil }

        var separator = body.lastIndex { ".,".contains($0) }
        if let last = separator, !(body.contains(".") && body.contains(",")) {
            if body.count(where: { $0 == body[last] }) > 1 {
                separator = nil
            } else if digits == 3, body.distance(from: last, to: body.endIndex) == 4 {
                separator = String(body[last]) == (locale.decimalSeparator ?? ".") ? last : nil
            }
        }
        var whole = body[..<(separator ?? body.endIndex)]
        let fraction = separator.map { body[body.index(after: $0)...] } ?? ""
        guard isDigits(fraction), fraction.count <= digits else { return nil }
        if let grouping = whole.first(where: { ".,".contains($0) }) {
            let groups = whole.split(separator: grouping, omittingEmptySubsequences: false)
            guard separator.map({ body[$0] != grouping }) ?? true, (1...3).contains(groups[0].count),
                groups.dropFirst().allSatisfy({ $0.count == 3 }), groups.allSatisfy(isDigits)
            else { return nil }
            whole = Substring(groups.joined())
        }
        guard !(whole.isEmpty && fraction.isEmpty) else { return nil }
        let number = whole + fraction + String(repeating: "0", count: digits - fraction.count)
        guard let minor = Int64((isNegative ? "-" : "") + number) else { return nil }
        self.init(minor: minor, currency: currency)
    }
}

// MARK: - JSON

extension Money: Codable {
    private enum CodingKeys: CodingKey { case minor, currency }

    /// `minor` is a string of digits (JSON numbers lose precision in some clients); an integer is read too.
    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        if let text = try? container.decode(String.self, forKey: .minor) {
            guard let value = Int64(text) else {
                throw DecodingError.dataCorruptedError(forKey: .minor, in: container, debugDescription: "not an integer of minor units")
            }
            minor = value
        } else {
            minor = try container.decode(Int64.self, forKey: .minor)
        }
        currency = try container.decode(String.self, forKey: .currency)
    }

    public func encode(to encoder: any Encoder) throws {
        var container = encoder.container(keyedBy: CodingKeys.self)
        try container.encode(String(minor), forKey: .minor)
        try container.encode(currency, forKey: .currency)
    }
}
