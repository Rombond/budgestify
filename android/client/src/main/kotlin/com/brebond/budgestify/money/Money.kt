package com.brebond.budgestify.money

import kotlinx.serialization.KSerializer
import kotlinx.serialization.Serializable
import kotlinx.serialization.SerializationException
import kotlinx.serialization.descriptors.PrimitiveKind
import kotlinx.serialization.descriptors.PrimitiveSerialDescriptor
import kotlinx.serialization.encoding.Decoder
import kotlinx.serialization.encoding.Encoder
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonDecoder
import kotlinx.serialization.json.jsonPrimitive
import java.math.BigDecimal
import java.math.BigInteger
import java.math.RoundingMode
import java.text.DecimalFormat
import java.text.NumberFormat
import java.util.Currency
import java.util.Locale

/**
 * An amount: a count of the currency's minor units plus its ISO 4217 code (ADR 0001). Every operation on amounts goes
 * through this file; nothing here is ever a Double.
 */
@Serializable
data class Money(
    @Serializable(with = MinorUnits::class) val minor: Long,
    val currency: String,
) {
    val isZero get() = minor == 0L
    val isNegative get() = minor < 0

    operator fun plus(other: Money): Money = sameCurrency(other) { Math.addExact(minor, other.minor) }
    operator fun minus(other: Money): Money = sameCurrency(other) { Math.subtractExact(minor, other.minor) }
    operator fun unaryMinus() = Money(Math.negateExact(minor), currency)
    fun abs() = if (isNegative) -this else this

    private inline fun sameCurrency(other: Money, compute: () -> Long): Money {
        require(currency == other.currency) { "cannot mix $currency and ${other.currency}" }
        return Money(compute(), currency)
    }

    /** One of [parts] equal parts, rounded down: "per day", never a sum to record. */
    fun per(parts: Int) = Money(Math.floorDiv(minor, parts), currency)

    /** How much of [total] this is, from 0 to 1: the length of a bar, never an amount. */
    fun shareOf(total: Money): Float {
        require(currency == total.currency) { "cannot mix $currency and ${total.currency}" }
        if (minor <= 0) return 0f
        if (total.minor <= 0) return 1f
        return (minor.toDouble() / total.minor).coerceIn(0.0, 1.0).toFloat()
    }

    /** The exchange rate that makes this amount into [received]; null when there is none to send. */
    fun rateTo(received: Money): String? {
        if (minor <= 0 || received.minor <= 0) return null
        return received.decimal().divide(decimal(), 15, RoundingMode.HALF_UP).stripTrailingZeros().takeIf { it.signum() > 0 }?.toPlainString()
    }

    /** What this amount is worth in [currency] at an exchange rate, to the nearest minor unit. */
    fun at(rate: String, currency: String): Money? {
        val digits = digits(currency) ?: return null
        val units = (decimal() * (rate.toBigDecimalOrNull() ?: return null)).setScale(digits, RoundingMode.HALF_UP).unscaledValue()
        return if (units.bitLength() < Long.SIZE_BITS) Money(units.toLong(), currency) else null
    }

    private fun decimal() = BigDecimal(BigInteger.valueOf(minor), digits(currency) ?: 2)

    /** The amount for a text field: no grouping, no symbol. */
    fun input(decimal: Char): String = decimal().toPlainString().replace('.', decimal)

    /** The amount to show. [plus] writes the sign of an inflow too. [whole] leaves the minor units out, rounded down. */
    fun format(locale: Locale, plus: Boolean = false, whole: Boolean = false): String {
        val digits = if (whole) 0 else digits(currency) ?: 2
        val shown = if (whole) decimal().setScale(0, RoundingMode.FLOOR) else decimal()
        val format = currencyFormat(locale, currency).apply {
            minimumFractionDigits = digits
            maximumFractionDigits = digits
        }
        // The sign goes in front in every language, as a real minus sign.
        val text = format.format(shown.abs())
        return when {
            minor < 0 -> "\u2212$text"
            plus && minor > 0 -> "+$text"
            else -> text
        }
    }

    companion object {
        private val table: Map<String, Int> by lazy {
            val text = Money::class.java.classLoader!!.getResourceAsStream("currency-digits.json")!!.use { it.reader().readText() }
            Json.decodeFromString<Map<String, Int>>(text)
        }

        /** The minor-unit digits of a currency the server knows (2 for EUR, 0 for JPY, 3 for BHD), else null. */
        fun digits(currency: String): Int? = table[currency]

        val currencies: Set<String> get() = table.keys

        /**
         * Reads a typed amount: "12", "12,5", "1 234,56", "1,234.56", "-3.10". With both separators the last one is the
         * decimal one. A lone separator is the decimal one, except "1,234" in a currency of 3 digits, read with [decimal].
         * Null when it is not an amount, has too many decimals, does not fit, or the currency is unknown.
         */
        fun parse(text: String, currency: String, decimal: Char): Money? {
            val digits = digits(currency) ?: return null
            var body = text.filterNot { it.isWhitespace() || it == '\u00a0' || it == '\u202f' }.replace('\u2212', '-')
            val negative = body.startsWith('-')
            if (negative || body.startsWith('+')) body = body.drop(1)
            if (body.any { it !in '0'..'9' && it != '.' && it != ',' }) return null

            val last = body.indexOfLast { it == '.' || it == ',' }
            val separator = when {
                last < 0 -> null
                '.' in body && ',' in body -> body[last]
                body.count { it == body[last] } > 1 -> null
                digits == 3 && body.length - last - 1 == 3 -> body[last].takeIf { it == decimal }
                else -> body[last]
            }
            var whole = if (separator == null) body else body.substring(0, last)
            val fraction = if (separator == null) "" else body.substring(last + 1)
            whole.firstOrNull { it == '.' || it == ',' }?.let { group ->
                if (group == separator || !Regex("""\d{1,3}(${Regex.escape(group.toString())}\d{3})+""").matches(whole)) return null
                whole = whole.replace(group.toString(), "")
            }
            if (whole.isEmpty() && fraction.isEmpty() || fraction.length > digits) return null
            val units = (if (negative) "-" else "") + whole + fraction.padEnd(digits, '0')
            return units.toLongOrNull()?.let { Money(it, currency) }
        }
    }
}

/** How [locale] writes amounts of [currency]: every amount and price on screen goes through it. */
fun currencyFormat(locale: Locale, currency: String): NumberFormat {
    val format = NumberFormat.getCurrencyInstance(locale)
    val known = currencyOf(currency)
    if (known == null) {
        // Its code at least: never the symbol of the locale's own currency.
        if (format is DecimalFormat) format.decimalFormatSymbols = format.decimalFormatSymbols.apply { currencySymbol = currency }
        return format
    }
    format.currency = known
    if (format is DecimalFormat && locale.country.isNotEmpty() && currencyOf(locale) == known) {
        val symbols = format.decimalFormatSymbols
        symbols.currencySymbol = homeSymbol(symbols.currencySymbol, locale.country)
        format.decimalFormatSymbols = symbols
    }
    return format
}

/** A country's own currency goes without the country: Android 12 writes "$ CA" in Canada, later versions "$". */
internal fun homeSymbol(symbol: String, country: String) = symbol.removeSuffix(country).trim().ifEmpty { symbol }

private fun currencyOf(locale: Locale): Currency? = try {
    Currency.getInstance(locale)
} catch (_: IllegalArgumentException) {
    null
}

/** The JDK's currency, or null for a code it does not know. */
private fun currencyOf(code: String): Currency? = try {
    Currency.getInstance(code)
} catch (_: IllegalArgumentException) {
    null
}

/** Minor units travel as text, because JSON numbers lose precision; the server may also send an integer. */
internal object MinorUnits : KSerializer<Long> {
    override val descriptor = PrimitiveSerialDescriptor("MinorUnits", PrimitiveKind.STRING)
    override fun serialize(encoder: Encoder, value: Long) = encoder.encodeString(value.toString())
    override fun deserialize(decoder: Decoder): Long {
        val text = if (decoder is JsonDecoder) decoder.decodeJsonElement().jsonPrimitive.content else decoder.decodeString()
        return text.toLongOrNull() ?: throw SerializationException("not an amount in minor units")
    }
}
