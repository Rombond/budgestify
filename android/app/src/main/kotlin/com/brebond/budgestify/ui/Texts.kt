package com.brebond.budgestify.ui

import android.content.Context
import android.content.res.Resources
import android.icu.text.MessageFormat
import android.text.format.DateFormat
import androidx.annotation.StringRes
import androidx.compose.runtime.Composable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.stringResource
import com.brebond.budgestify.R
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.money.currencyFormat
import java.math.BigDecimal
import java.text.DecimalFormatSymbols
import java.text.NumberFormat
import java.time.LocalDate
import java.time.OffsetDateTime
import java.time.YearMonth
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.temporal.ChronoUnit
import java.time.temporal.TemporalAccessor
import java.util.Locale

/** A text of ../locales, an ICU message: `text(R.string.home_review_count, "count" to 5)`. */
@Composable
@ReadOnlyComposable
fun text(@StringRes id: Int, vararg args: Pair<String, Any>): String = message(stringResource(id), locale(), args)

fun Context.text(@StringRes id: Int, vararg args: Pair<String, Any>): String = message(getString(id), resources.configuration.locales[0].withRegion(), args)

/** The same as [locale] outside of a composition. */
fun Context.locale(): Locale = resources.configuration.locales[0].withRegion()

private fun message(pattern: String, locale: Locale, args: Array<out Pair<String, Any>>): String =
    if ('{' in pattern || "''" in pattern) MessageFormat(pattern, locale).format(args.toMap()) else pattern

/** The app's language with the device's region: French on a Canadian phone writes a dollar "$", not "$ CA". */
@Composable
@ReadOnlyComposable
fun locale(): Locale = LocalConfiguration.current.locales[0].withRegion()

private fun Locale.withRegion(): Locale {
    if (country.isNotEmpty()) return this
    val device = Resources.getSystem().configuration.locales
    return (0 until device.size()).map(device::get).firstOrNull { it.language == language && it.country.isNotEmpty() } ?: this
}

/** Amounts are hidden (Appearance): every amount shows as dots. */
val LocalHideAmounts = staticCompositionLocalOf { false }

@Composable
@ReadOnlyComposable
fun Money.text(plus: Boolean = false): String = if (LocalHideAmounts.current) HIDDEN_AMOUNT else format(locale(), plus)

const val HIDDEN_AMOUNT = "••••"

fun decimalSeparator(locale: Locale): Char = if (DecimalFormatSymbols.getInstance(locale).decimalSeparator == ',') ',' else '.'

/** A ratio the API sends as a decimal text, "0.256" as "25,6 %". */
@Composable
@ReadOnlyComposable
fun percent(ratio: String, digits: Int = 1): String =
    NumberFormat.getPercentInstance(locale()).apply { maximumFractionDigits = digits }.format(BigDecimal(ratio)).replace('-', '\u2212')

/** A price per unit, which the API sends as a decimal text: it can have more digits than the currency. */
@Composable
@ReadOnlyComposable
fun price(price: String, currency: String, plus: Boolean = false): String {
    val value = BigDecimal(price)
    val format = currencyFormat(locale(), currency).apply { maximumFractionDigits = 4 }
    return (if (plus && value.signum() > 0) "+" else "") + format.format(value).replace('-', '\u2212')
}

@Composable
@ReadOnlyComposable
fun number(value: String): String = NumberFormat.getNumberInstance(locale()).apply { maximumFractionDigits = 8 }.format(BigDecimal(value)).replace('-', '\u2212')

/** The day it was here at that instant: the server says it in UTC. */
fun OffsetDateTime.day(): LocalDate = atZoneSameInstant(ZoneId.systemDefault()).toLocalDate()

// Dates: the API's civil dates are "2026-12-22", its months "2026-12".

@Composable
@ReadOnlyComposable
fun date(date: TemporalAccessor, skeleton: String): String = dateInside(date, skeleton).replaceFirstChar { it.titlecase(locale()) }

/** A date inside a sentence, with the capitals of the language: "lundi" in French, "Monday" in English. Never change its case. */
@Composable
@ReadOnlyComposable
fun dateInside(date: TemporalAccessor, skeleton: String): String {
    val locale = locale()
    return DateTimeFormatter.ofPattern(DateFormat.getBestDateTimePattern(locale, skeleton), locale).format(date)
}

/** Without its year when there is no doubt: this year, or the months to come. */
@Composable
@ReadOnlyComposable
fun shortDate(date: LocalDate): String {
    val today = LocalDate.now()
    return dateInside(date, if (date.year == today.year || date > today && date < today.plusMonths(11)) "dMMM" else "dMMMyyyy")
}

@Composable @ReadOnlyComposable fun fullDate(date: LocalDate) = date(date, "EEEEdMMMMyyyy")
@Composable @ReadOnlyComposable fun monthName(month: YearMonth) = date(month.atDay(1), "LLLL")
@Composable @ReadOnlyComposable fun monthAndYear(month: YearMonth) = date(month.atDay(1), "LLLLyyyy")

/** "Hier", "Lundi 21 décembre": the head of a day's Transactions. */
@Composable
@ReadOnlyComposable
fun dayTitle(day: LocalDate, today: LocalDate = LocalDate.now()): String = when (ChronoUnit.DAYS.between(day, today)) {
    0L -> text(R.string.m_day_today)
    1L -> text(R.string.m_day_yesterday)
    else -> date(day, if (day.year == today.year) "EEEEdMMMM" else "EEEEdMMMMyyyy")
}

/** The same in a row: "Hier", "21 déc.". */
@Composable
@ReadOnlyComposable
fun dayShort(day: LocalDate, today: LocalDate = LocalDate.now()): String =
    if (ChronoUnit.DAYS.between(day, today) in 0..1) dayTitle(day, today) else shortDate(day)

@Composable
@ReadOnlyComposable
fun shortMonth(month: YearMonth): String = date(month, "LLL")
