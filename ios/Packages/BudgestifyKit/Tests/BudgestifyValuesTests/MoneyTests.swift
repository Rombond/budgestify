import BudgestifyValues
import Foundation
import Testing

struct MoneyTests {
    let french = Locale(identifier: "fr_CA")
    let english = Locale(identifier: "en_CA")

    // The same cases as the web app's money.test.ts: one typed text is one amount on every client.
    @Test(arguments: [
        ("12", "EUR", 1200), ("12.5", "EUR", 1250), ("12,05", "EUR", 1205), ("1 234,56", "EUR", 123456),
        ("1,234.56", "EUR", 123456), ("1.234.567,89", "EUR", 123_456_789), ("-3.10", "EUR", -310), (".5", "EUR", 50),
        ("5.", "EUR", 500), ("0.29", "EUR", 29), ("1500", "JPY", 1500), ("12.50", "HUF", 1250), ("1.5", "IQD", 1500),
        ("1,234.5", "IQD", 1_234_500), ("1\u{202F}234,56", "CAD", 123456), ("1\u{A0}234,56", "CAD", 123456), ("−3,10", "CAD", -310),
        ("92233720368547758.07", "EUR", Int64.max), ("-92233720368547758.08", "EUR", Int64.min),
    ])
    func readsTypedAmounts(text: String, currency: String, minor: Int64) {
        #expect(Money(typed: text, currency: currency, locale: english)?.minor == minor)
    }

    @Test(arguments: ["", ".", "-", "abc", "1.234", "1,2,3", "12,34,56", "--1", "1e3", "92233720368547758.08", "١٢"])
    func refusesWhatIsNotAnAmount(text: String) {
        #expect(Money(typed: text, currency: "EUR", locale: english) == nil)
    }

    @Test func refusesMoreDecimalsThanTheCurrencyHas() {
        #expect(Money(typed: "1.5", currency: "JPY", locale: english) == nil)
        #expect(Money(typed: "1.2345", currency: "IQD", locale: english) == nil)
        #expect(Money(typed: "1", currency: "XXX", locale: english) == nil)
    }

    @Test func readsAnAmbiguousSeparatorAsTheLanguageDoes() {
        #expect(Money(typed: "1,234", currency: "IQD", locale: french)?.minor == 1234)
        #expect(Money(typed: "1,234", currency: "IQD", locale: english)?.minor == 1_234_000)
        #expect(Money(typed: "1.234", currency: "IQD", locale: english)?.minor == 1234)
    }

    @Test(arguments: [(-310, "EUR", "-3.10"), (5, "EUR", "0.05"), (1500, "JPY", "1500"), (1234, "IQD", "1.234"), (Int64.min, "EUR", "-92233720368547758.08")])
    func writesAnAmountForAField(minor: Int64, currency: String, text: String) {
        let money = Money(minor: minor, currency: currency)
        #expect(money.fieldText(locale: english) == text)
        #expect(Money(typed: money.fieldText(locale: french), currency: currency, locale: french) == money)
    }

    @Test func formatsWithTheDigitsOfTheServer() {
        let spaces: (String) -> String = { $0.replacing("\u{A0}", with: " ").replacing("\u{202F}", with: " ") }
        #expect(spaces(Money(minor: 269_296, currency: "CAD").formatted(locale: french)) == "2 692,96 $")
        #expect(Money(minor: 269_296, currency: "CAD").formatted(locale: english) == "$2,692.96")
        #expect(spaces(Money(minor: 198_500, currency: "CAD").formatted(sign: .always, locale: french)) == "+1 985,00 $")
        #expect(spaces(Money(minor: 1500, currency: "JPY").formatted(locale: french)) == "1 500 ¥")
        #expect(Money(minor: 1250, currency: "HUF").formatted(locale: english).contains("12.50"))
        #expect(Money(minor: Int64.max, currency: "CAD").formatted(locale: english) == "$92,233,720,368,547,758.07")
        #expect(Money(minor: 0, currency: "CAD").formatted(sign: .always, locale: english) == "$0.00")
    }

    @Test func tellsTheDollarsApart() {
        let american = Money(minor: 40_000, currency: "USD")
        #expect(american.formatted(locale: french).hasSuffix("$ US") || american.formatted(locale: french).hasSuffix("$\u{A0}US"))
        #expect(american.formatted(locale: english) == "US$400.00")
    }

    @Test func travelsAsAStringOfMinorUnits() throws {
        let money = Money(minor: Int64.max, currency: "CAD")
        let json = try JSONEncoder().encode(money)
        #expect(String(decoding: json, as: UTF8.self).contains("\"9223372036854775807\""))
        #expect(try JSONDecoder().decode(Money.self, from: json) == money)
        #expect(try JSONDecoder().decode(Money.self, from: Data(#"{"minor": -5, "currency": "EUR"}"#.utf8)).minor == -5)
        #expect(throws: DecodingError.self) { try JSONDecoder().decode(Money.self, from: Data(#"{"minor": "1.5", "currency": "EUR"}"#.utf8)) }
    }

    @Test func addsOnlyWhatCanBeAdded() {
        let ten = Money(minor: 1000, currency: "CAD")
        #expect(Money.sum([ten, ten, Money(minor: -500, currency: "CAD")]) == Money(minor: 1500, currency: "CAD"))
        #expect(Money.sum([ten, Money(minor: 1, currency: "EUR")]) == nil)
        #expect(Money.sum([ten, Money(minor: Int64.max, currency: "CAD")]) == nil)
        #expect(Money.sum([]) == nil)
        #expect(ten.negated == Money(minor: -1000, currency: "CAD"))
        #expect(Money(minor: 11000, currency: "CAD").ratio(to: Money(minor: 12000, currency: "CAD")) == 11.0 / 12.0)
    }
}

struct DayTests {
    @Test func isACivilDate() throws {
        let day = try #require(Day("2026-12-20"))
        #expect(day.description == "2026-12-20")
        #expect(try JSONDecoder().decode([Day].self, from: Data(#"["2026-12-20"]"#.utf8)) == [day])
        #expect(day.adding(days: 12) == Day("2027-01-01"))
        #expect(day.days(to: Day("2027-01-01")!) == 12)
        #expect(Day("2026-01-31")!.adding(months: 1) == Day("2026-02-28"))
        #expect(day.lastOfMonth == Day("2026-12-31"))
        #expect(Day("2026-02-30") == nil && Day("2026-2-3") == nil && Day("") == nil)
    }

    @Test func dependsOnTheHouseholdsTimeZone() throws {
        let lateInMontreal = try Date("2026-12-21T02:30:00Z", strategy: .iso8601)
        #expect(Day(lateInMontreal, in: TimeZone(identifier: "America/Montreal")!) == Day("2026-12-20"))
        #expect(Day(lateInMontreal, in: .gmt) == Day("2026-12-21"))
    }

    @Test func isWrittenInTheReadersLanguage() {
        #expect(Day("2026-12-20")!.formatted(.dateTime.weekday(.wide).day().month(.wide), locale: Locale(identifier: "fr_CA")) == "dimanche 20 décembre")
    }

    @Test func theRateOfATransferGivesBackTheAmountReceived() throws {
        let sent = Money(minor: 33_333, currency: "CAD")
        let received = Money(minor: 24_719, currency: "USD")
        let rate = try #require(sent.rate(to: received))
        #expect(rate.wholeMatch(of: /[0-9]+(\.[0-9]+)?/) != nil)
        #expect(rate.count <= 30)
        let value = try #require(Decimal(string: rate)) * Decimal(string: "333.33")!
        #expect(abs(value - Decimal(string: "247.19")!) < Decimal(string: "0.0001")!)
        // no minor unit on one side
        #expect(Money(minor: 10_000, currency: "CAD").rate(to: Money(minor: 11_000, currency: "JPY")) == "110")
        #expect(Money(minor: 0, currency: "CAD").rate(to: received) == nil)
    }

    @Test func givesBackTheAmountReceivedFromTheRate() throws {
        let sent = Money(minor: 33_333, currency: "CAD")
        for received in [Money(minor: 24_719, currency: "USD"), Money(minor: 38_201, currency: "JPY"), Money(minor: 1, currency: "EUR")] {
            #expect(sent.converted(at: try #require(sent.rate(to: received)), to: received.currency) == received)
        }
        #expect(sent.converted(at: "abc", to: "USD") == nil)
        #expect(sent.converted(at: "1", to: "XYZ") == nil)
    }
}
