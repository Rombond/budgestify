package com.brebond.budgestify.money

import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Test
import java.util.Locale

class MoneyTest {
    private fun parsed(text: String, currency: String = "CAD", decimal: Char = ',') = Money.parse(text, currency, decimal)?.minor

    @Test fun `reads what a person types`() {
        assertEquals(1200L, parsed("12"))
        assertEquals(1250L, parsed("12,5"))
        assertEquals(1250L, parsed("12.5"))
        assertEquals(123456L, parsed("1 234,56"))
        assertEquals(123456L, parsed("1\u202f234,56"))
        assertEquals(123456L, parsed("1,234.56"))
        assertEquals(-310L, parsed("-3,10"))
        assertEquals(-310L, parsed("\u22123,10"))
        assertEquals(50L, parsed(",5"))
        assertEquals(1234567L, parsed("12,345.67"))
    }

    @Test fun `follows the digits of the currency`() {
        assertEquals(500L, parsed("500", "JPY"))
        assertNull(parsed("500,5", "JPY"))
        assertEquals(12500L, parsed("12,500", "BHD", ','))
        assertEquals(12500000L, parsed("12,500", "BHD", '.'))
        assertEquals(1250L, parsed("12,50", "HUF"))
    }

    @Test fun `refuses what is not an amount`() {
        for (text in listOf("", "-", ",", "abc", "12,345", "1.2.3", "1,23,45", "12 $", "1,234,56")) assertNull(text, parsed(text))
        assertNull(parsed("12", "XXZ"))
        assertNull(parsed("92233720368547758,08"))
        assertEquals(Long.MAX_VALUE, parsed("92233720368547758,07"))
        assertEquals(Long.MIN_VALUE, parsed("-92233720368547758,08"))
    }

    @Test fun `writes an amount a field reads back`() {
        for (money in listOf(Money(1250, "CAD"), Money(-5, "CAD"), Money(12500, "BHD"), Money(500, "JPY"), Money(Long.MIN_VALUE, "CAD"))) {
            for (decimal in listOf(',', '.')) assertEquals(money, Money.parse(money.input(decimal), money.currency, decimal))
        }
        assertEquals("-0,05", Money(-5, "CAD").input(','))
    }

    @Test fun `formats with the locale and the currency's digits`() {
        assertEquals("2 692,96 $", Money(269296, "CAD").format(Locale.CANADA_FRENCH).plainSpaces())
        assertEquals("−58,00 $", Money(-5800, "CAD").format(Locale.CANADA_FRENCH).plainSpaces())
        assertEquals("+1 985,00 $", Money(198500, "CAD").format(Locale.CANADA_FRENCH, plus = true).plainSpaces())
        assertEquals("0,00 $", Money(0, "CAD").format(Locale.CANADA_FRENCH, plus = true).plainSpaces())
        assertEquals("−$58.00", Money(-5800, "USD").format(Locale.US))
        assertEquals("¥500", Money(500, "JPY").format(Locale.US))
        assertEquals("$92,233,720,368,547,758.07", Money(Long.MAX_VALUE, "USD").format(Locale.US))
    }

    @Test fun `without its minor units an amount never says more than there is`() {
        fun whole(minor: Long, currency: String = "CAD") = Money(minor, currency).format(Locale.CANADA_FRENCH, whole = true).plainSpaces()
        assertEquals("2 674 $", whole(267402))
        assertEquals("2 674 $", whole(267499))
        assertEquals("\u22122 675 $", whole(-267402))
        assertEquals("0 $", whole(99))
        assertEquals("500 \u00a5", Money(500, "JPY").format(Locale.CANADA_FRENCH, whole = true).plainSpaces())
    }

    @Test fun `splits per day without giving more than there is`() {
        assertEquals(Money(333, "CAD"), Money(1000, "CAD").per(3))
        assertEquals(Money(-334, "CAD"), Money(-1000, "CAD").per(3))
    }

    @Test fun `adds and refuses to mix or overflow`() {
        assertEquals(Money(300, "CAD"), Money(100, "CAD") + Money(200, "CAD"))
        assertEquals(Money(-100, "CAD"), Money(100, "CAD") - Money(200, "CAD"))
        assertEquals(Money(-100, "CAD"), -Money(100, "CAD"))
        assertThrows(IllegalArgumentException::class.java) { Money(1, "CAD") + Money(1, "EUR") }
        assertThrows(ArithmeticException::class.java) { Money(Long.MAX_VALUE, "CAD") + Money(1, "CAD") }
    }

    @Test fun `is a string of minor units in JSON and also reads an integer`() {
        assertEquals("""{"minor":"9007199254740993","currency":"CAD"}""", Json.encodeToString(Money(9007199254740993, "CAD")))
        assertEquals(Money(-5, "CAD"), Json.decodeFromString<Money>("""{"minor":"-5","currency":"CAD"}"""))
        assertEquals(Money(5, "CAD"), Json.decodeFromString<Money>("""{"currency":"CAD","minor":5}"""))
        assertThrows(IllegalArgumentException::class.java) { Json.decodeFromString<Money>("""{"minor":1.5,"currency":"CAD"}""") }
    }

    @Test fun `a currency the phone does not know goes by its code, never by the phone's own`() {
        assertEquals("ZZZ25.00", currencyFormat(Locale.US, "ZZZ").format(25))
        assertEquals("25,00 ZZZ", currencyFormat(Locale.CANADA_FRENCH, "ZZZ").format(25).plainSpaces())
    }

    private fun String.plainSpaces() = replace('\u00a0', ' ').replace('\u202f', ' ')

    @Test fun `a country writes its own currency without its name`() {
        assertEquals("$", homeSymbol("$\u00a0CA", "CA"))
        assertEquals("$", homeSymbol("$", "CA"))
        assertEquals("€", homeSymbol("€", "FR"))
        assertEquals("R$", homeSymbol("R$", "BR"))
        assertEquals("CHF", homeSymbol("CHF", "CH"))
        assertEquals("CA", homeSymbol("CA", "CA"))
    }
}
