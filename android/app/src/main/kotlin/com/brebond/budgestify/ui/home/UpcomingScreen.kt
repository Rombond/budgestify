package com.brebond.budgestify.ui.home

import com.brebond.budgestify.ui.dayNow
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.DueItem
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.components.ActionIcon
import com.brebond.budgestify.ui.components.Choice
import com.brebond.budgestify.ui.components.DueRow
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.GroupTitle
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.Message
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.SectionTitle
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.date
import com.brebond.budgestify.ui.keeping
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.monthAndYear
import com.brebond.budgestify.ui.monthName
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.rememberFollowed
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import java.time.DayOfWeek
import java.time.LocalDate
import java.time.YearMonth
import java.time.format.TextStyle
import java.time.temporal.WeekFields

private val OPEN = setOf(DueItem.State.OVERDUE, DueItem.State.DUE, DueItem.State.UPCOMING)

@Composable
fun UpcomingScreen() {
    val navigator = LocalNavigator.current
    var calendar by rememberSaveable { mutableStateOf(false) }
    val today = dayNow()
    var month by rememberFollowed(YearMonth.from(today).toString())
    var day by rememberFollowed(today.toString())
    // The list goes to the end of next month; the calendar shows the month it is on.
    val shown = YearMonth.parse(month)
    val from = if (calendar) shown.atDay(1) else today.minusDays(330)
    val to = if (calendar) shown.atEndOfMonth() else YearMonth.from(today).plusMonths(1).atEndOfMonth()
    val items = load("due/$from/$to") { Shown(from, it.recurring.listDueItems(from.toString(), to.toString())) }.keeping()
    LoadedPage(text(R.string.due_title), items, actions = { ActionIcon(R.drawable.ic_add, text(R.string.home_due_addCharge)) { navigator.open(Route.EditCharge()) } }, choices = {
        block("view") { Choice(listOf(false to text(R.string.m_due_list), true to text(R.string.m_due_calendar)), calendar) { calendar = it } }
        // The calendar has its own way to another month, unless it could not be read.
        if (calendar && items.state.value == null && items.state.error != null) block("month") { GroupCard { MonthBar(shown, Modifier.padding(12.dp)) { month = it.toString() } } }
    }) { read ->
        val due = read.items
        // What was read before stays while another month, or the list, is on its way: it says nothing of this one.
        val current = read.from == from
        if (calendar) {
            val picked = LocalDate.parse(day).takeIf { YearMonth.from(it) == shown } ?: today.takeIf { YearMonth.from(it) == shown } ?: shown.atDay(1)
            val byDay = due.filter { YearMonth.from(LocalDate.parse(it.date)) == shown }.groupBy { LocalDate.parse(it.date) }
            block("calendar") {
                MonthCard(shown, byDay, picked, { day = it.toString() }) { month = it.toString() }
            }
            if (current) block("day") {
                Column {
                    SectionTitle(date(picked, "EEEEdMMMM"))
                    val items = byDay[picked].orEmpty()
                    if (items.isEmpty()) Footnote(text(R.string.m_due_nothingThatDay))
                    else Rows(items) { DueRow(it, state(it) ?: book.category(book.charge(it.chargeId)?.categoryId)?.name.orEmpty()) { navigator.open(Route.Due(it.chargeId, it.date)) } }
                }
            }
        } else if (!current) {
            if (items.state.error == null) block("wait") { Footnote(text(R.string.common_loading)) }
        } else list(due.filter { it.state in OPEN }, today) { navigator.open(Route.Due(it.chargeId, it.date)) }
    }
}

/** Due items, and the day they were read [from]. */
private class Shown(val from: LocalDate, val items: List<DueItem>)

private fun LazyListScope.list(items: List<DueItem>, today: LocalDate, onClick: (DueItem) -> Unit) {
    if (items.isEmpty()) {
        block("none") { Message(R.drawable.ic_event, Hue.GREEN, text(R.string.due_title), text(R.string.due_empty)) }
        return
    }
    val endOfWeek = today.plusDays(7L - today.dayOfWeek.value)
    val groups = items.sortedBy { it.date }.groupBy {
        val date = LocalDate.parse(it.date)
        when {
            it.state == DueItem.State.OVERDUE -> "overdue"
            date <= endOfWeek -> "week"
            else -> YearMonth.from(date).toString()
        }
    }
    for ((group, lines) in groups) block(group, gap = false) {
        Column {
            GroupTitle(when (group) {
                "overdue" -> text(R.string.due_state_overdue)
                "week" -> text(R.string.m_due_thisWeek)
                else -> monthName(YearMonth.parse(group))
            })
            Rows(lines) { item ->
                val date = LocalDate.parse(item.date)
                val whenDue = if (group == "week") date(date, "EEEEdMMMM") else shortDate(date)
                DueRow(item, if (book.charge(item.chargeId)?.shared == true) "$whenDue · ${text(R.string.tx_shared)}" else whenDue) { onClick(item) }
            }
        }
    }
    block("how") { Footnote(text(R.string.m_due_how)) }
}

@Composable
private fun state(item: DueItem): String? = when (item.state) {
    DueItem.State.MATCHED -> text(R.string.due_state_matched)
    DueItem.State.SKIPPED -> text(R.string.due_state_skipped)
    DueItem.State.OVERDUE -> text(R.string.due_state_overdue)
    else -> null
}

@Composable
private fun MonthBar(month: YearMonth, modifier: Modifier = Modifier, onMonth: (YearMonth) -> Unit) = Row(modifier, verticalAlignment = Alignment.CenterVertically) {
    Text(monthAndYear(month), Modifier.weight(1f).padding(start = 8.dp), style = MaterialTheme.typography.titleMedium)
    ActionIcon(R.drawable.ic_chevron_left, text(R.string.due_previous)) { onMonth(month.minusMonths(1)) }
    ActionIcon(R.drawable.ic_chevron_right, text(R.string.due_next)) { onMonth(month.plusMonths(1)) }
}

@Composable
private fun MonthCard(month: YearMonth, due: Map<LocalDate, List<DueItem>>, picked: LocalDate, onPick: (LocalDate) -> Unit, onMonth: (YearMonth) -> Unit) {
    val locale = locale()
    val first: DayOfWeek = WeekFields.of(locale).firstDayOfWeek
    val book = book
    GroupCard {
        Column(Modifier.padding(12.dp)) {
            MonthBar(month, onMonth = onMonth)
            Row(Modifier.clearAndSetSemantics {}) {
                for (i in 0L..6L) Text(first.plus(i).getDisplayName(TextStyle.NARROW_STANDALONE, locale).uppercase(locale), Modifier.weight(1f), textAlign = TextAlign.Center, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            val start = month.atDay(1).let { it.minusDays(((it.dayOfWeek.value - first.value + 7) % 7).toLong()) }
            var week = start
            while (week <= month.atEndOfMonth()) {
                Row {
                    for (i in 0L..6L) {
                        val date = week.plusDays(i)
                        Box(Modifier.weight(1f).heightIn(min = 52.dp), Alignment.TopCenter) {
                            if (YearMonth.from(date) == month) Day(date, date == picked, due[date].orEmpty().map { book.look(book.charge(it.chargeId)?.categoryId).hue }) { onPick(date) }
                        }
                    }
                }
                week = week.plusWeeks(1)
            }
        }
    }
}

@Composable
private fun Day(date: LocalDate, picked: Boolean, hues: List<Hue>, onClick: () -> Unit) {
    val label = date(date, "EEEEdMMMM") + if (hues.isEmpty()) "" else ", " + text(R.string.m_due_count, "count" to hues.size)
    Column(
        Modifier.fillMaxWidth().clip(CircleShape).clickable(onClick = onClick).semantics(mergeDescendants = true) { contentDescription = label; selected = picked }.padding(vertical = 2.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Box(Modifier.size(36.dp).clip(CircleShape).background(if (picked) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.surface.copy(alpha = 0f)), Alignment.Center) {
            Text("${date.dayOfMonth}", Modifier.clearAndSetSemantics {}, style = MaterialTheme.typography.bodyLarge, color = if (picked) MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.onSurface)
        }
        Spacer(Modifier.height(2.dp))
        Row(Modifier.height(6.dp), Arrangement.spacedBy(3.dp)) { hues.distinct().take(3).forEach { Box(Modifier.size(6.dp).clip(CircleShape).background(it.colors.solid)) } }
    }
}
