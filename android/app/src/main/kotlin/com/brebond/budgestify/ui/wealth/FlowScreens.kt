package com.brebond.budgestify.ui.wealth

import android.content.Intent
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.Cashflow
import com.brebond.budgestify.api.models.CashflowNodeKind
import com.brebond.budgestify.api.models.Household
import com.brebond.budgestify.api.models.ReportCategoryAmount
import com.brebond.budgestify.api.models.SpendingReport
import com.brebond.budgestify.api.models.SpendingReportMonth
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.NO_CATEGORY
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.budget.MonthPicker
import com.brebond.budgestify.ui.components.Bar
import com.brebond.budgestify.ui.components.BarChart
import com.brebond.budgestify.ui.components.Choice
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.IconTile
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.Message
import com.brebond.budgestify.ui.components.Notice
import com.brebond.budgestify.ui.components.Page
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.SectionTitle
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.components.rowTitle
import com.brebond.budgestify.ui.dateInside
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.percent
import com.brebond.budgestify.ui.rememberFollowed
import com.brebond.budgestify.ui.shortMonth
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import com.brebond.budgestify.ui.theme.LocalPalette
import java.math.BigDecimal
import java.math.RoundingMode
import java.time.YearMonth

/** What came in and where it went in a month. Bars, not a Sankey: they read on a phone and aloud. */
@Composable
fun CashflowScreen() {
    var picked by rememberFollowed(YearMonth.now().toString())
    var householdId by rememberSaveable { mutableStateOf<String?>(null) }
    val homes = LocalBook.current.state.value?.homes.orEmpty()
    val scope = householdId.takeIf { id -> homes.any { it.id == id } }
    val data = load("cashflow/$scope/$picked") { it.budget.getCashflow(picked, scope) }
    LoadedPage(text(R.string.m_flow_title), data, choices = {
        block("month") { MonthPicker(YearMonth.parse(picked)) { picked = it.toString() } }
        if (homes.isNotEmpty()) block("scope") { Choice(listOf(null to text(R.string.balances_you)) + homes.map { it.id to it.name }, scope) { householdId = it } }
    }) { flow ->
        val income = flow.income
        val expenses = flow.expenses
        if (income == null || expenses == null) {
            block("none") { Footnote(text(R.string.reports_empty)) }
            return@LoadedPage
        }
        block("total") {
            val most = if (income.minor > expenses.minor) income else expenses
            GroupCard {
                Column(Modifier.padding(20.dp), Arrangement.spacedBy(8.dp)) {
                    Side(text(R.string.m_flow_in), income, income.shareOf(most), LocalPalette.current.income, MaterialTheme.colorScheme.primary)
                    Side(text(R.string.m_flow_out), expenses, expenses.shareOf(most), MaterialTheme.colorScheme.onSurface, Hue.ORANGE.colors.solid)
                    val left = income - expenses
                    Text(text(if (left.isNegative) R.string.m_flow_short else R.string.m_flow_left, "amount" to left.abs().text()), style = MaterialTheme.typography.titleSmall)
                }
            }
        }
        val spent = flow.spending()
        if (spent.isNotEmpty()) block("where") {
            val most = spent.first().amount
            Column {
                SectionTitle(text(R.string.m_flow_where))
                GroupCard {
                    spent.forEachIndexed { index, part ->
                        if (index > 0) RowDivider(72.dp)
                        val look = if (part.other) NO_CATEGORY else book.look(part.categoryId)
                        Row(Modifier.padding(16.dp), Arrangement.spacedBy(16.dp), Alignment.CenterVertically) {
                            IconTile(look)
                            Column(Modifier.weight(1f), Arrangement.spacedBy(6.dp)) {
                                Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                                    Text(if (part.other) text(R.string.m_flow_others) else book.category(part.categoryId)?.name ?: text(R.string.reports_uncategorised), Modifier.weight(1f), style = rowTitle)
                                    Text(part.amount.text(), style = MaterialTheme.typography.bodyLarge)
                                }
                                Bar(part.amount.shareOf(most), look.hue.colors.solid)
                            }
                        }
                    }
                }
            }
        }
        if (flow.unconverted.isNotEmpty()) block("skipped") { Notice(R.drawable.ic_warning, text(R.string.m_flow_skipped, "count" to flow.unconverted.size)) }
        val personal = flow.personalCharges
        if (personal != null && personal.minor != 0L) block("personal") { Footnote(text(R.string.cashflow_personalCharges, "amount" to personal.text())) }
    }
}

@Composable
private fun Side(name: String, amount: Money, share: Float, ink: Color, bar: Color) = Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
    Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Text(name, Modifier.weight(1f), color = MaterialTheme.colorScheme.onSurfaceVariant)
        Text(amount.text(), style = MaterialTheme.typography.titleMedium, color = ink)
    }
    Bar(share, bar, height = 12.dp)
}

private class Spent(val categoryId: String?, val other: Boolean, val amount: Money)

private fun Cashflow.spending(): List<Spent> {
    val into = links.groupBy { it.target }
    return nodes.filter { it.kind == CashflowNodeKind.EXPENSE || it.kind == CashflowNodeKind.EXPENSE_OTHER }.mapNotNull { node ->
        into[node.id]?.map { it.amount }?.reduce(Money::plus)?.let { Spent(node.categoryId, node.kind == CashflowNodeKind.EXPENSE_OTHER, it) }
    }.sortedByDescending { it.amount.minor }
}

/** How months are put together: the size of a bar, and how many are shown. */
private enum class Pace(val months: Int, val bars: Int, val label: Int) { MONTH(1, 6, R.string.m_reports_month), QUARTER(3, 5, R.string.m_reports_quarter), YEAR(12, 4, R.string.m_reports_year) }

/** The months of one bar, from [first] on. */
private class Span(val first: YearMonth, val months: List<SpendingReportMonth>) {
    val spent: Money = months.map { it.expenses }.reduce(Money::plus)
    val categories: Map<String?, Money> = months.flatMap { it.categories }.filter { it.kind == ReportCategoryAmount.Kind.EXPENSE }.groupBy { it.categoryId }.mapValues { (_, all) -> all.map { it.total }.reduce(Money::plus) }
}

private fun start(period: Pace): YearMonth {
    val now = YearMonth.now()
    return now.minusMonths(((now.monthValue - 1) % period.months).toLong())
}

@Composable
private fun Span.name(period: Pace, short: Boolean) = when (period) {
    Pace.MONTH -> if (short) shortMonth(first) else dateInside(first.atDay(1), "LLLL")
    Pace.QUARTER -> text(R.string.m_reports_quarterName, "number" to (first.monthValue + 2) / 3, "year" to if (short) "${first.year % 100}" else "${first.year}")
    Pace.YEAR -> "${first.year}"
}

@Composable
fun ReportsScreen() {
    val state = LocalBook.current.state
    val homes = state.value?.homes.orEmpty()
    if (state.value != null && homes.isEmpty()) return Page(text(R.string.reports_title)) {
        block("none") {
            val navigator = LocalNavigator.current
            Message(R.drawable.ic_bar_chart, Hue.PINK, text(R.string.m_reports_none), text(R.string.m_reports_noneBody), text(R.string.m_household_create), { navigator.open(Route.NewHousehold(trip = false)) })
        }
    }
    homes.firstOrNull()?.let { Reports(homes, it.id) }
}

@Composable
private fun Reports(homes: List<Household>, first: String) {
    val context = LocalContext.current
    var householdId by rememberSaveable { mutableStateOf(first) }
    var period by rememberSaveable { mutableStateOf(Pace.MONTH) }
    val last = start(period)
    val from = last.minusMonths(period.months * (period.bars - 1L))
    val data = load("reports/$householdId/$period/$from") { it.reports.getSpendingByCategory(householdId, "$from", "${YearMonth.now()}") }
    LoadedPage(text(R.string.reports_title), data, choices = {
        if (homes.size > 1) block("scope") { Choice(homes.map { it.id to it.name }, householdId) { householdId = it } }
        block("period") { Choice(Pace.entries.map { it to text(it.label) }, period) { period = it } }
    }) { report ->
        val spans = report.months.sortedBy { it.month }.groupBy { from.plusMonths((java.time.temporal.ChronoUnit.MONTHS.between(from, YearMonth.parse(it.month)) / period.months) * period.months) }.map { (first, months) -> Span(first, months) }
        val now = spans.lastOrNull()
        if (now == null || spans.all { it.spent.minor == 0L }) {
            block("empty") { Footnote(text(R.string.reports_empty)) }
            return@LoadedPage
        }
        val before = spans.getOrNull(spans.lastIndex - 1)
        block("spent") {
            GroupCard {
                Column(Modifier.padding(20.dp)) {
                    Text(text(R.string.reports_tab_spending), color = MaterialTheme.colorScheme.onSurfaceVariant)
                    Text(now.spent.text(), style = MaterialTheme.typography.headlineLarge)
                    if (before != null && before.spent.minor > 0) {
                        val change = BigDecimal(now.spent.minor - before.spent.minor).divide(BigDecimal(before.spent.minor), 4, RoundingMode.HALF_EVEN)
                        val words = if (change.signum() > 0) R.string.m_reports_more else R.string.m_reports_less
                        Text(text(words, "ratio" to percent(change.abs().toPlainString(), 0), "before" to before.name(period, short = false)), color = if (change.signum() > 0) MaterialTheme.colorScheme.error else LocalPalette.current.income)
                    }
                    BarChart(spans.map { Triple(it.name(period, short = true), it.spent.minor, it.spent.text()) }, MaterialTheme.colorScheme.primary.copy(alpha = 0.3f), MaterialTheme.colorScheme.primary, Modifier.padding(top = 16.dp))
                }
            }
        }
        if (before != null) {
            val zero = Money(0, report.currency)
            val changes = (now.categories.keys + before.categories.keys)
                .map { it to ((now.categories[it] ?: zero) - (before.categories[it] ?: zero)) }.filter { it.second.minor != 0L }.sortedByDescending { it.second.abs().minor }
            if (changes.isNotEmpty()) block("changes") {
                val book = book
                val top = changes.filter { (id, _) -> id == null || book.category(id)?.parent == null }.take(6)
                Column {
                    SectionTitle(text(R.string.m_reports_changed))
                    Rows(top) { (id, change) ->
                        ListRow(id?.let { book.category(it)?.name } ?: text(R.string.reports_uncategorised), subtitle = text(R.string.m_reports_versus, "before" to before.name(period, short = false)), leading = { IconTile(book.look(id)) }) {
                            Text(change.text(plus = true), style = MaterialTheme.typography.bodyLarge, color = if (change.isNegative) LocalPalette.current.income else MaterialTheme.colorScheme.onSurface)
                        }
                    }
                }
            }
        }
        if (report.unconverted.isNotEmpty()) block("skipped") { Notice(R.drawable.ic_warning, text(R.string.m_flow_skipped, "count" to report.unconverted.size)) }
        block("export") {
            val names = report.months.flatMap { it.categories }.mapNotNull { it.categoryId }.distinct().associateWith { book.category(it)?.path }
            val none = text(R.string.reports_uncategorised)
            val title = text(R.string.reports_title)
            FilledTonalButton({
                val send = Intent(Intent.ACTION_SEND).setType("text/csv").putExtra(Intent.EXTRA_SUBJECT, title).putExtra(Intent.EXTRA_TEXT, report.csv { names[it] ?: none })
                context.startActivity(Intent.createChooser(send, null))
            }, Modifier.fillMaxWidth().heightIn(min = 56.dp)) { Text(text(R.string.m_reports_export), style = MaterialTheme.typography.titleMedium) }
        }
    }
}

/** The same table for a spreadsheet: a line per month and category, its own amount without that of its subcategories. */
private fun SpendingReport.csv(name: (String?) -> String) = buildString {
    appendLine("month,kind,category,amount,currency")
    for (month in months) for (row in month.categories) {
        if (row.own.minor != 0L) appendLine("${month.month},${row.kind.value},\"${name(row.categoryId).replace("\"", "\"\"")}\",${row.own.input('.')},$currency")
    }
}
