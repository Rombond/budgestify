package com.brebond.budgestify.ui

import androidx.compose.runtime.Composable
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.Schedule
import java.time.LocalDate

/** "Tous les mois, le 10", with how it ends if it does. */
@Composable
fun Schedule.text(): String {
    val from = LocalDate.parse(start)
    val mode = dayMode ?: Schedule.DayMode.FIXED
    val rule = when (unit) {
        Schedule.Unit.WEEK -> text(R.string.recurring_rule_week, "every" to every, "on" to date(from, "EEEE").replaceFirstChar(Char::lowercase))
        Schedule.Unit.MONTH -> text(R.string.recurring_rule_month, "every" to every, "mode" to mode.value, "on" to "${from.dayOfMonth}")
        Schedule.Unit.YEAR -> text(R.string.recurring_rule_year, "every" to every, "mode" to mode.value, "on" to if (mode == Schedule.DayMode.FIXED) date(from, "dMMMM") else date(from, "LLLL").replaceFirstChar(Char::lowercase))
        else -> text(R.string.recurring_rule_day, "every" to every)
    }
    val ends = end?.let { text(R.string.recurring_rule_until, "date" to shortDate(LocalDate.parse(it))) } ?: count?.let { text(R.string.recurring_rule_times, "count" to it) }
    return listOfNotNull(rule, ends).joinToString(", ")
}
