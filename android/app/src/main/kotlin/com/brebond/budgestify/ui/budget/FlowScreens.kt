package com.brebond.budgestify.ui.budget

import com.brebond.budgestify.ui.monthNow
import android.content.Intent
import androidx.annotation.StringRes
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListScope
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
import com.brebond.budgestify.api.models.SavingsFlow
import com.brebond.budgestify.api.models.SavingsReport
import com.brebond.budgestify.api.models.SpendingReport
import com.brebond.budgestify.api.models.SpendingReportMonth
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.Look
import com.brebond.budgestify.ui.NO_CATEGORY
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.components.Amount
import com.brebond.budgestify.ui.components.Bar
import com.brebond.budgestify.ui.components.BarChart
import com.brebond.budgestify.ui.components.Chevron
import com.brebond.budgestify.ui.components.Choice
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.IconTile
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.MenuTile
import com.brebond.budgestify.ui.components.Message
import com.brebond.budgestify.ui.components.Notice
import com.brebond.budgestify.ui.components.Page
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.SectionTitle
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.components.clickableRow
import com.brebond.budgestify.ui.components.largeText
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
import com.brebond.budgestify.ui.transactions.Filters
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import java.math.BigDecimal
import java.math.RoundingMode
import java.time.YearMonth

/** What came in and where it went in a month. Bars, not a Sankey: they read on a phone and aloud. */
@Composable
fun CashflowScreen() {
    var picked by rememberFollowed(monthNow().toString())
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
        if (income == null || expenses == null || income.isZero && expenses.isZero) block("none") { Footnote(text(R.string.m_flow_empty)) }
        else {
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
            val month = YearMonth.parse(picked)
            val lines = Filters(from = month.atDay(1).toString(), to = month.atEndOfMonth().toString(), shared = scope != null, mine = scope == null, householdId = scope)
            branches(flow.branches(income = false), R.string.m_flow_where, lines.copy(uncategorised = true, spending = true), lines)
            branches(flow.branches(income = true), R.string.m_flow_from, lines.copy(uncategorised = true, income = true), lines)
        }
        if (flow.unconverted.isNotEmpty()) block("skipped") { Notice(R.drawable.ic_warning, text(R.string.m_flow_skipped, "count" to flow.unconverted.size)) }
        val personal = flow.personalCharges
        if (personal != null && personal.minor != 0L) block("personal") { Footnote(text(R.string.cashflow_personalCharges, "amount" to personal.text())) }
    }
}

/**
 * What came from each category, or went to it; a row opens its Transactions: those of [none] without a category, of [lines]
 * with one, in both directions since a refund counts in the category of its expense.
 */
private fun LazyListScope.branches(branches: List<Branch>, @StringRes title: Int, none: Filters, lines: Filters) {
    if (branches.isEmpty()) return
    block(title) {
        val navigator = LocalNavigator.current
        val all = branches.map { it.amount }.reduce(Money::plus)
        Column {
            SectionTitle(text(title))
            GroupCard {
                branches.forEachIndexed { index, part ->
                    if (index > 0) RowDivider(72.dp)
                    val name = if (part.other) text(R.string.m_flow_others) else book.category(part.categoryId)?.name ?: text(R.string.reports_uncategorised)
                    BranchRow(name, if (part.other) NO_CATEGORY else book.look(part.categoryId), part.amount, part.amount.shareOf(branches.first().amount), part.amount.ratioOf(all),
                        // No list holds what is grouped.
                        if (part.other) null else ({ navigator.open(Route.Lines(name, if (part.categoryId == null) none else lines.copy(categoryId = part.categoryId))) }))
                }
            }
        }
    }
}

@Composable
private fun BranchRow(name: String, look: Look, amount: Money, length: Float, ratio: String?, onClick: (() -> Unit)?) {
    Row(Modifier.clickableRow(onClick).padding(16.dp), verticalAlignment = Alignment.CenterVertically) {
        IconTile(look)
        Spacer(Modifier.width(16.dp))
        Column(Modifier.weight(1f), Arrangement.spacedBy(6.dp)) {
            val figures = @Composable {
                if (ratio != null) Text(percent(ratio, 0), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                Text(amount.text(), style = MaterialTheme.typography.bodyLarge)
            }
            if (largeText) { Text(name, style = rowTitle); figures() }
            else Row(horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) { Text(name, Modifier.weight(1f), style = rowTitle); figures() }
            Bar(length, look.hue.colors.solid)
        }
        // The bars keep the same length.
        if (onClick != null) Chevron() else Spacer(Modifier.width(24.dp))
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

/** [other]: several small categories in one. */
private class Branch(val categoryId: String?, val other: Boolean, val amount: Money)

/** The largest first. */
private fun Cashflow.branches(income: Boolean): List<Branch> {
    val amounts = links.groupBy { if (income) it.source else it.target }
    val rest = if (income) CashflowNodeKind.INCOME_OTHER else CashflowNodeKind.EXPENSE_OTHER
    return nodes.filter { it.kind == rest || it.kind == if (income) CashflowNodeKind.INCOME else CashflowNodeKind.EXPENSE }.mapNotNull { node ->
        amounts[node.id]?.map { it.amount }?.reduce(Money::plus)?.let { Branch(node.categoryId, node.kind == rest, it) }
    }.sortedByDescending { it.amount.minor }
}

/** A decimal ratio, as the API writes them; null out of nothing. */
private fun Money.ratioOf(total: Money): String? =
    if (total.minor <= 0) null else BigDecimal(minor).divide(BigDecimal(total.minor), 4, RoundingMode.HALF_EVEN).toPlainString()

/** How months are put together: the size of a bar, and how many are shown. */
private enum class Pace(val months: Int, val bars: Int, val label: Int) { MONTH(1, 6, R.string.m_reports_month), QUARTER(3, 5, R.string.m_reports_quarter), YEAR(12, 4, R.string.m_reports_year) }

/** The months of one bar, from [first] on. */
private class Span(val first: YearMonth, val months: List<SpendingReportMonth>) {
    val spent: Money = months.map { it.expenses }.reduce(Money::plus)
    val categories: Map<String?, Money> = months.flatMap { it.categories }.filter { it.kind == ReportCategoryAmount.Kind.EXPENSE }.groupBy { it.categoryId }.mapValues { (_, all) -> all.map { it.total }.reduce(Money::plus) }
}

private fun start(period: Pace): YearMonth {
    val now = monthNow()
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
    val me = LocalBook.current.state.value?.me?.id
    var householdId by rememberSaveable { mutableStateOf(first) }
    var period by rememberSaveable { mutableStateOf(Pace.MONTH) }
    val last = start(period)
    val from = last.minusMonths(period.months * (period.bars - 1L))
    val data = load("reports/$householdId/$period/$from") { api ->
        coroutineScope {
            // Without it the rest of the report still shows.
            val savings = async {
                try {
                    api.reports.getSavings(householdId, "$last", "${monthNow()}")
                } catch (e: CancellationException) {
                    throw e
                } catch (_: Exception) {
                    null
                }
            }
            ReportsData(api.reports.getSpendingByCategory(householdId, "$from", "${monthNow()}"), savings.await())
        }
    }
    LoadedPage(text(R.string.reports_title), data, choices = {
        if (homes.size > 1) block("scope") { Choice(homes.map { it.id to it.name }, householdId) { householdId = it } }
        block("period") { Choice(Pace.entries.map { it to text(it.label) }, period) { period = it } }
    }) { (report, savings) ->
        val spans = report.months.sortedBy { it.month }.groupBy { from.plusMonths((java.time.temporal.ChronoUnit.MONTHS.between(from, YearMonth.parse(it.month)) / period.months) * period.months) }.map { (first, months) -> Span(first, months) }
        val now = spans.lastOrNull()
        if (now == null || spans.all { it.spent.minor == 0L }) {
            block("empty") { Footnote(text(R.string.reports_empty)) }
            kept(savings, me, householdId)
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
        kept(savings, me, householdId)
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

private data class ReportsData(val spending: SpendingReport, val savings: SavingsReport?)

/** What the User kept of their income, then the way to what was planned. */
private fun LazyListScope.kept(savings: SavingsReport?, me: String?, householdId: String) {
    val mine = savings?.months.orEmpty().flatMap { it.members }.filter { it.memberId == me }.map { it.total }
    if (savings != null && mine.any { !it.income.isZero || !it.expenses.isZero }) block("savings") { Savings(savings, mine, householdId) }
    block("planned") {
        val navigator = LocalNavigator.current
        GroupCard {
            ListRow(text(R.string.reports_tab_plan), subtitle = text(R.string.m_planned_hint), leading = { MenuTile(R.drawable.ic_done_all, Hue.BLUE) }, chevron = true, onClick = { navigator.open(Route.Planned(householdId)) })
        }
    }
}

@Composable
private fun Savings(report: SavingsReport, mine: List<SavingsFlow>, householdId: String) {
    val income = mine.map { it.income }.reduce(Money::plus)
    val saved = mine.map { it.savings }.reduce(Money::plus)
    Column {
        SectionTitle(text(R.string.m_savings_yours))
        GroupCard {
            ListRow(text(R.string.reports_section_income)) { Amount(income) }
            RowDivider()
            ListRow(text(R.string.reports_col_expenses)) { Amount(mine.map { it.expenses }.reduce(Money::plus)) }
            RowDivider()
            ListRow(text(R.string.reports_col_savings), subtitle = saved.ratioOf(income)?.let { text(R.string.m_savings_rate, "percent" to percent(it, 0)) }) {
                Text(saved.text(), style = MaterialTheme.typography.titleMedium, color = if (saved.isNegative) MaterialTheme.colorScheme.error else LocalPalette.current.income)
            }
        }
        if (report.unconverted.isNotEmpty()) Footnote(text(R.string.reports_unconverted, "count" to report.unconverted.size))
        if (report.unattributed.isNotEmpty()) Footnote(text(R.string.reports_unattributed, "count" to report.unattributed.size))
        Footnote(text(R.string.m_savings_scope, "household" to book.household(householdId)?.name.orEmpty()))
    }
}

/** The same table for a spreadsheet: a line per month and category, its own amount without that of its subcategories. */
private fun SpendingReport.csv(name: (String?) -> String) = buildString {
    appendLine("month,kind,category,amount,currency")
    for (month in months) for (row in month.categories) {
        if (row.own.minor != 0L) appendLine("${month.month},${row.kind.value},\"${name(row.categoryId).replace("\"", "\"\"")}\",${row.own.input('.')},$currency")
    }
}
