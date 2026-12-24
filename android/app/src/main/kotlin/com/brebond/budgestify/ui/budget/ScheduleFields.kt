package com.brebond.budgestify.ui.budget

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.Schedule
import com.brebond.budgestify.ui.components.Choice
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.DateDialog
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.PickRow
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.rememberTyped
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import kotlinx.serialization.json.Json
import java.time.LocalDate

val ScheduleSaver = Saver<Schedule, String>({ Json.encodeToString(it) }, { Json.decodeFromString<Schedule>(it) })

/** The server refuses one that ends before it starts. */
val Schedule.isValid get() = end.let { it == null || it >= start }

/** Whether the other rules than a fixed day exist for this pace. */
private val Schedule.Unit.hasLastDay get() = this == Schedule.Unit.MONTH || this == Schedule.Unit.YEAR

private enum class SchedulePick { REPEAT, DAY, START, END, UNTIL }

/** How often something comes back, from when and until when. */
@Composable
fun ScheduleFields(schedule: Schedule, onChange: (Schedule) -> Unit) {
    var picking by rememberTyped("schedulePicking") { mutableStateOf<SchedulePick?>(null) }
    Column {
        GroupCard {
            PickRow(text(R.string.m_charge_repeat), repeat(schedule)) { picking = SchedulePick.REPEAT }
            RowDivider()
            if (schedule.unit.hasLastDay) {
                PickRow(text(R.string.m_charge_day), day(schedule)) { picking = SchedulePick.DAY }
                RowDivider()
            }
            PickRow(text(R.string.recurring_field_start), shortDate(LocalDate.parse(schedule.start))) { picking = SchedulePick.START }
            RowDivider()
            PickRow(text(R.string.recurring_field_ends), schedule.end?.let { shortDate(LocalDate.parse(it)) } ?: schedule.count?.let { text(R.string.recurring_rule_times, "count" to it) } ?: text(R.string.recurring_ends_never)) { picking = SchedulePick.END }
        }
        if (!schedule.isValid) Text(text(R.string.recurring_error_end), Modifier.padding(8.dp), color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
    }
    val close = { picking = null }
    when (picking) {
        SchedulePick.REPEAT -> RepeatSheet(schedule, close, onChange)
        SchedulePick.DAY -> ChoiceSheet(text(R.string.m_charge_day), close) {
            GroupCard {
                listOf(Schedule.DayMode.FIXED, Schedule.DayMode.LAST_DAY, Schedule.DayMode.LAST_BUSINESS_DAY).forEachIndexed { index, mode ->
                    if (index > 0) RowDivider()
                    ListRow(day(schedule.copy(dayMode = mode)), onClick = { onChange(schedule.copy(dayMode = mode)); close() }) { Chosen((schedule.dayMode ?: Schedule.DayMode.FIXED) == mode) }
                }
            }
        }
        SchedulePick.START -> DateDialog(LocalDate.parse(schedule.start), close) { onChange(schedule.copy(start = it.toString())) }
        SchedulePick.END -> ChoiceSheet(text(R.string.recurring_field_ends), close) {
            var times by rememberSaveable { mutableStateOf(schedule.count?.toString().orEmpty()) }
            GroupCard {
                ListRow(text(R.string.recurring_ends_never), onClick = { onChange(schedule.copy(end = null, count = null)); close() }) { Chosen(schedule.end == null && schedule.count == null) }
                RowDivider()
                ListRow(text(R.string.recurring_ends_date), chevron = true, onClick = { picking = SchedulePick.UNTIL })
                RowDivider()
                ListRow(text(R.string.recurring_ends_count)) { Number(times, text(R.string.recurring_field_count)) { typed -> times = typed; typed.toIntOrNull()?.takeIf { it in 1..100_000 }?.let { onChange(schedule.copy(end = null, count = it)) } } }
            }
        }
        SchedulePick.UNTIL -> DateDialog(schedule.end?.let(LocalDate::parse) ?: LocalDate.parse(schedule.start).plusYears(1), close) { onChange(schedule.copy(end = it.toString(), count = null)) }
        null -> {}
    }
}

@Composable
fun Chosen(on: Boolean) {
    if (on) Icon(painterResource(R.drawable.ic_check), text(R.string.m_chosen), tint = MaterialTheme.colorScheme.primary)
}

@Composable
fun Number(value: String, label: String, onChange: (String) -> Unit) =
    OutlinedTextField(value, { onChange(it.filter(Char::isDigit).take(6)) }, Modifier.width(96.dp).semantics { contentDescription = label }, singleLine = true, shape = RoundedCornerShape(12.dp), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number))

/** "Tous les mois", without the day. */
@Composable
private fun repeat(schedule: Schedule): String = schedule.copy(end = null, count = null).text().substringBefore(',')

@Composable
private fun day(schedule: Schedule): String = when {
    schedule.dayMode == Schedule.DayMode.LAST_DAY -> text(R.string.recurring_dayMode_last_day)
    schedule.dayMode == Schedule.DayMode.LAST_BUSINESS_DAY -> text(R.string.recurring_dayMode_last_business_day)
    schedule.unit == Schedule.Unit.MONTH -> text(R.string.m_charge_onThe, "day" to LocalDate.parse(schedule.start).dayOfMonth)
    else -> text(R.string.recurring_dayMode_fixed)
}

private val COMMON = listOf(1 to Schedule.Unit.WEEK, 2 to Schedule.Unit.WEEK, 1 to Schedule.Unit.MONTH, 3 to Schedule.Unit.MONTH, 6 to Schedule.Unit.MONTH, 1 to Schedule.Unit.YEAR)

/** The usual paces in one tap, any other one below. */
@Composable
private fun RepeatSheet(schedule: Schedule, onClose: () -> Unit, onPick: (Schedule) -> Unit) = ChoiceSheet(text(R.string.m_charge_repeat), onClose) {
    fun with(every: Int, unit: Schedule.Unit) = schedule.copy(every = every, unit = unit, dayMode = if (unit.hasLastDay) schedule.dayMode else Schedule.DayMode.FIXED)
    var every by rememberSaveable { mutableStateOf(schedule.every.toString()) }
    GroupCard {
        COMMON.forEachIndexed { index, (count, unit) ->
            if (index > 0) RowDivider()
            ListRow(repeat(with(count, unit)), onClick = { onPick(with(count, unit)); onClose() }) { Chosen(schedule.every == count && schedule.unit == unit) }
        }
    }
    GroupCard {
        Row(Modifier.padding(16.dp), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
            Text(text(R.string.recurring_field_every), Modifier.weight(1f))
            Number(every, text(R.string.recurring_field_every)) { typed -> every = typed; typed.toIntOrNull()?.takeIf { it in 1..1000 }?.let { onPick(with(it, schedule.unit)) } }
        }
        val count = every.toIntOrNull() ?: 1
        Choice(
            listOf(Schedule.Unit.DAY to R.string.recurring_unit_day, Schedule.Unit.WEEK to R.string.recurring_unit_week, Schedule.Unit.MONTH to R.string.recurring_unit_month, Schedule.Unit.YEAR to R.string.recurring_unit_year).map { (unit, label) -> unit to text(label, "every" to count) },
            schedule.unit, Modifier.padding(start = 16.dp, end = 16.dp, bottom = 16.dp),
        ) { onPick(with(count.coerceIn(1, 1000), it)) }
    }
}
