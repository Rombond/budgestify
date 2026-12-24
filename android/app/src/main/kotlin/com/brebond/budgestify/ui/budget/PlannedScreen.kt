package com.brebond.budgestify.ui.budget

import com.brebond.budgestify.ui.monthNow
import androidx.annotation.StringRes
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.PlanRow
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.components.Bar
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.IconTile
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.Notice
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.SectionTitle
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.components.largeText
import com.brebond.budgestify.ui.components.rowTitle
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.rememberFollowed
import com.brebond.budgestify.ui.text
import java.time.YearMonth

/** What the Recurring charges and Caps of a Household planned for a month, against what happened. */
@Composable
fun PlannedScreen(householdId: String) {
    var picked by rememberFollowed(monthNow().toString())
    val data = load("planned/$householdId/$picked") { it.reports.getPlannedVsActual(householdId, picked, picked) }
    val known = LocalBook.current.state.value
    LoadedPage(text(R.string.reports_tab_plan), data, choices = { block("month") { MonthPicker(YearMonth.parse(picked)) { picked = it.toString() } } }) { report ->
        val month = report.months.firstOrNull()
        if (month == null) block("none") { Footnote(text(R.string.reports_empty)) }
        else {
            block("total") {
                GroupCard {
                    Column(Modifier.padding(20.dp).semantics(mergeDescendants = true) {}, Arrangement.spacedBy(8.dp)) {
                        Text("${book.household(householdId)?.name.orEmpty()} · ${text(R.string.reports_tab_spending)}", color = MaterialTheme.colorScheme.onSurfaceVariant)
                        Text(month.actualExpenses.text(), style = MaterialTheme.typography.headlineLarge)
                        Against(month.plannedExpenses, month.actualExpenses, MaterialTheme.colorScheme.primary)
                    }
                }
            }
            // A category at the top already counts those under it.
            val rows = month.rows.filter { known?.category(it.categoryId)?.parent == null && !(it.planned.isZero && it.actual.isZero) }
            plan(R.string.reports_section_expense, rows.filter { it.kind == PlanRow.Kind.EXPENSE })
            plan(R.string.reports_section_income, rows.filter { it.kind == PlanRow.Kind.INCOME })
        }
        if (report.unconverted.isNotEmpty()) block("skipped") { Notice(R.drawable.ic_warning, text(R.string.reports_unconverted, "count" to report.unconverted.size)) }
    }
}

private fun LazyListScope.plan(@StringRes title: Int, rows: List<PlanRow>) {
    if (rows.isNotEmpty()) block(title) {
        Column {
            SectionTitle(text(title))
            Rows(rows) { PlannedRow(it) }
        }
    }
}

@Composable
private fun PlannedRow(row: PlanRow) {
    val look = book.look(row.categoryId)
    Row(Modifier.semantics(mergeDescendants = true) {}.padding(16.dp), verticalAlignment = Alignment.CenterVertically) {
        IconTile(look)
        Spacer(Modifier.width(16.dp))
        Column(Modifier.weight(1f), Arrangement.spacedBy(6.dp)) {
            val name = book.category(row.categoryId)?.name ?: text(R.string.reports_uncategorised)
            Beside({ modifier -> Text(name, modifier, style = rowTitle) }) { Text(row.actual.text(), style = MaterialTheme.typography.bodyLarge) }
            Against(row.planned, row.actual, look.hue.colors.solid, income = row.kind == PlanRow.Kind.INCOME)
        }
    }
}

/** How far the plan was followed. Receiving more than planned is not going over it. */
@Composable
private fun Against(planned: Money, actual: Money, color: Color, income: Boolean = false) {
    val quiet = MaterialTheme.colorScheme.onSurfaceVariant
    val small = MaterialTheme.typography.bodyMedium
    if (planned.isZero) return Text(text(R.string.m_planned_nothing), color = quiet, style = small)
    val gap = actual - planned
    val over = !income && gap.minor > 0
    Bar(actual.shareOf(planned), if (over) MaterialTheme.colorScheme.error else color)
    Beside({ modifier -> Text(text(R.string.m_planned_of, "amount" to planned.text()), modifier, color = quiet, style = small) }) {
        if (!gap.isZero) Text(gap.text(plus = true), color = if (over) MaterialTheme.colorScheme.error else quiet, style = small)
    }
}

/** Two texts on a line, one under the other with large text. */
@Composable
private fun Beside(first: @Composable (Modifier) -> Unit, last: @Composable () -> Unit) {
    if (largeText) Column { first(Modifier); last() }
    else Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) { first(Modifier.weight(1f)); last() }
}
