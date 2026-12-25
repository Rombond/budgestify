package com.brebond.budgestify.ui.budget

import com.brebond.budgestify.ui.monthNow
import com.brebond.budgestify.ui.dayNow
import android.icu.text.ListFormatter
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.CapReport
import com.brebond.budgestify.api.models.CapStatus
import com.brebond.budgestify.api.models.ForecastTotals
import com.brebond.budgestify.api.models.HouseholdKind
import com.brebond.budgestify.api.models.LeftToLive
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.components.ActionIcon
import com.brebond.budgestify.ui.components.CapRow
import com.brebond.budgestify.ui.components.CardShape
import com.brebond.budgestify.ui.components.Choice
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.MenuRow
import com.brebond.budgestify.ui.components.MenuTile
import com.brebond.budgestify.ui.components.Notice
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.SectionTitle
import com.brebond.budgestify.ui.components.Amount
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.components.largeText
import com.brebond.budgestify.ui.home.AccountButton
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.monthAndYear
import com.brebond.budgestify.ui.monthName
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Navigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.rememberFollowed
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import com.brebond.budgestify.ui.theme.LocalPalette
import com.brebond.budgestify.ui.transactions.Filters
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import java.time.LocalDate
import java.time.YearMonth

private class BudgetData(val leftToLive: LeftToLive, val caps: List<Pair<String?, CapReport>>)

@Composable
fun BudgetScreen() {
    val navigator = LocalNavigator.current
    var picked by rememberFollowed(monthNow().toString())
    val month = YearMonth.parse(picked)
    val data = load("budget/$picked") { api ->
        coroutineScope {
            val leftToLive = async { api.budget.getLeftToLive(picked) }
            val scopes = listOf(null) + api.ledger.listHouseholds().filterNot { it.archived }.map { it.id }
            BudgetData(leftToLive.await(), scopes.map { async { it to api.budget.getCapStatus(picked, it) } }.awaitAll())
        }
    }
    LoadedPage(text(R.string.budget_title), data, root = true, actions = {
        ActionIcon(R.drawable.ic_event_repeat, text(R.string.budget_ltl_charges)) { navigator.open(Route.Charges) }
        AccountButton()
    }, choices = {
        block("month") { MonthPicker(month) { picked = it.toString() } }
    }) { budget ->
        block("ltl") { Summary(budget.leftToLive) { navigator.open(Route.LeftToLive(picked.takeIf { month != monthNow() })) } }
        val withCaps = budget.caps.filter { it.second.statuses.isNotEmpty() }
        if (withCaps.isEmpty()) block("caps") { Caps(null, null) { navigator.open(Route.NewCap(picked)) } }
        withCaps.forEachIndexed { index, (householdId, report) ->
            block("caps/$householdId") {
                Caps(householdId, report, fix = index == 0) { navigator.open(Route.NewCap(picked)) }
            }
        }
        block("understand") {
            Column {
                SectionTitle(text(R.string.m_budget_understand))
                GroupCard {
                    MenuRow(R.drawable.ic_account_tree, Hue.TEAL, text(R.string.nav_cashflow), Route.Cashflow)
                    RowDivider(64.dp)
                    MenuRow(R.drawable.ic_bar_chart, Hue.PINK, text(R.string.reports_title), Route.Reports)
                }
            }
        }
        block("more") {
            GroupCard {
                MenuRow(R.drawable.ic_event_repeat, Hue.GREEN, text(R.string.budget_ltl_charges), Route.Charges, "${book.charges.size}")
                RowDivider(64.dp)
                MenuRow(R.drawable.ic_auto_awesome, Hue.VIOLET, text(R.string.m_budget_scenarios), Route.Scenarios)
            }
        }
    }
}

@Composable
fun MonthPicker(month: YearMonth, onPick: (YearMonth) -> Unit) {
    Box(Modifier.fillMaxWidth(), Alignment.Center) {
        Surface(shape = CircleShape, color = LocalPalette.current.card) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                ActionIcon(R.drawable.ic_chevron_left, text(R.string.budget_month_previous)) { onPick(month.minusMonths(1)) }
                Text(monthAndYear(month), Modifier.padding(horizontal = 12.dp), style = MaterialTheme.typography.titleMedium)
                ActionIcon(R.drawable.ic_chevron_right, text(R.string.budget_month_next)) { onPick(month.plusMonths(1)) }
            }
        }
    }
}

@Composable
private fun Summary(data: LeftToLive, onClick: () -> Unit) {
    val totals = data.together ?: data.totals
    Surface(onClick, Modifier.fillMaxWidth(), shape = CardShape, color = LocalPalette.current.card) {
        Column(Modifier.padding(20.dp), Arrangement.spacedBy(12.dp)) {
            if (totals.isEmpty()) Text(text(R.string.budget_ltl_empty), color = MaterialTheme.colorScheme.onSurfaceVariant)
            totals.forEachIndexed { index, total ->
                Column {
                    Row {
                        Text(text(R.string.home_ltl_heading), Modifier.weight(1f), style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        if (index == 0) Icon(painterResource(R.drawable.ic_chevron_right), null, tint = MaterialTheme.colorScheme.outline)
                    }
                    Text(total.leftToLive.text(), style = MaterialTheme.typography.headlineLarge)
                    Split(total)
                }
            }
        }
    }
}

/** What the Left to live holds from other currencies, and what it leaves out for want of an exchange rate. */
@Composable
fun otherCurrencies(data: LeftToLive): List<String> = listOf(R.string.home_ltl_converted to data.converted, R.string.home_ltl_unconverted to data.unconverted)
    .filter { !it.second.isNullOrEmpty() }
    .map { (label, totals) -> text(label, "amounts" to ListFormatter.getInstance(locale()).format(totals.orEmpty().map { it.leftToLive.text() })) }

/** Where the month's income goes: charges, spending, and what is left. */
@Composable
private fun Split(total: ForecastTotals) {
    val parts = listOf(
        Triple(Hue.BLUE.colors.solid, text(R.string.m_budget_charges), total.charges.abs()),
        Triple(Hue.ORANGE.colors.solid, text(R.string.m_budget_spent), total.spentOutsideCharges),
    )
    val left = MaterialTheme.colorScheme.primary
    Row(Modifier.padding(vertical = 12.dp).fillMaxWidth().height(12.dp), Arrangement.spacedBy(4.dp)) {
        (parts.map { it.first to it.third.shareOf(total.income) } + (left to total.leftToLive.shareOf(total.income))).filter { it.second > 0f }.forEach { (color, share) ->
            Box(Modifier.weight(share).height(12.dp).clip(CircleShape).background(color))
        }
    }
    val legend = parts + Triple(MaterialTheme.colorScheme.outlineVariant, text(R.string.budget_whatif_income), total.income)
    if (largeText) Column { legend.forEach { Legend(it, Modifier) } } else Row { legend.forEach { Legend(it, Modifier.weight(1f)) } }
}

@Composable
private fun Legend(part: Triple<Color, String, Money>, modifier: Modifier) {
    Column(modifier) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Box(Modifier.size(8.dp).clip(CircleShape).background(part.first).clearAndSetSemantics {})
            Spacer(Modifier.width(6.dp))
            Text(part.second, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        Text(part.third.text(), style = MaterialTheme.typography.titleSmall)
    }
}

@Composable
private fun Caps(householdId: String?, report: CapReport?, fix: Boolean = true, onFix: () -> Unit) {
    val navigator = LocalNavigator.current
    val name = book.household(householdId)?.name
    Column {
        SectionTitle(if (name == null) text(R.string.budget_caps_heading) else "${text(R.string.budget_caps_heading)} · $name", action = if (fix) text(R.string.m_budget_fix) else null, onAction = onFix)
        if (report == null) Footnote(text(R.string.home_caps_empty))
        else Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            // The closest to their limit first.
            report.statuses.sortedWith(compareByDescending<CapStatus> { it.over }.thenByDescending { it.spent.shareOf(it.cap) }).forEach { GroupCard { val route = Route.CapDetail(it.categoryId, report.month); CapRow(it, navigator.shows(route)) { navigator.open(route) } } }
            for (alert in report.alerts) Text(
                text(R.string.budget_caps_alerts_item, "name" to capName(alert.categoryId), "cap" to alert.cap.text(), "list" to ListFormatter.getInstance(locale()).format(alert.childrenIds.map { capName(it) }), "children" to alert.childrenCaps.text()),
                Modifier.padding(horizontal = 8.dp), color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall,
            )
            if (report.unconverted.isNotEmpty()) Notice(R.drawable.ic_warning, text(R.string.reports_unconverted, "count" to report.unconverted.size))
        }
    }
}

@Composable
private fun capName(categoryId: String) = book.category(categoryId)?.name.orEmpty()

/** How the Left to live of [picked], or of this month, is worked out: the User's, or that of a Household. */
@Composable
fun LeftToLiveScreen(picked: String?) {
    val navigator = LocalNavigator.current
    val today = dayNow()
    val month = picked?.let(YearMonth::parse) ?: YearMonth.from(today)
    var householdId by rememberSaveable { mutableStateOf<String?>(null) }
    val homes = LocalBook.current.state.value?.homes.orEmpty()
    val scope = householdId.takeIf { id -> homes.any { it.id == id } }
    val data = load("ltl/$month/$scope") { it.budget.getLeftToLive(month.toString(), scope) }
    LoadedPage(text(R.string.home_ltl_heading), data, choices = {
        if (homes.isNotEmpty()) block("scope") { Choice(listOf(null to text(R.string.balances_you)) + homes.map { it.id to it.name }, scope) { householdId = it } }
    }) { leftToLive ->
        val totals = leftToLive.together ?: leftToLive.totals
        if (totals.isEmpty()) block("none") { Footnote(text(if (month == YearMonth.from(today)) R.string.home_ltl_empty else R.string.budget_ltl_empty)) }
        for (total in totals) calculation(total, month, today, navigator, scope)
        if (!leftToLive.converted.isNullOrEmpty() || !leftToLive.unconverted.isNullOrEmpty()) block("currencies", gap = false) { Column { otherCurrencies(leftToLive).forEach { Footnote(it) } } }
        val parts = leftToLive.parts.orEmpty().filter { it.totals.isNotEmpty() }
        if (parts.isNotEmpty()) block("parts") {
            Column {
                SectionTitle(text(R.string.m_ltl_parts))
                GroupCard {
                    leftToLive.totals.forEach { ListRow(text(R.string.home_ltl_own), leading = { MenuTile(R.drawable.ic_person, Hue.GREEN) }) { Amount(it.leftToLive) } }
                    for (part in parts) for (total in part.totals) {
                        RowDivider(64.dp)
                        ListRow(text(R.string.home_ltl_part, "household" to book.household(part.householdId)?.name.orEmpty()), leading = { if (book.household(part.householdId)?.kind == HouseholdKind.TRIP) MenuTile(R.drawable.ic_flight, Hue.TEAL) else MenuTile(R.drawable.ic_home, Hue.BLUE) }) { Amount(total.leftToLive) }
                    }
                }
            }
        }
        val unresolved = leftToLive.parts.orEmpty().sumOf { it.unresolved }
        if (unresolved > 0) block("unresolved", gap = false) { Footnote(text(R.string.home_ltl_unresolved, "count" to unresolved)) }
        block("how") {
            val home = book.household(scope)
            Footnote(if (home == null) "${text(R.string.budget_ltl_hint)} ${text(R.string.m_ltl_how)}" else text(R.string.m_ltl_howHousehold, "household" to home.name))
        }
    }
}

private fun LazyListScope.calculation(total: ForecastTotals, month: YearMonth, today: LocalDate, navigator: Navigator, householdId: String?) {
    // The User's figures hold their part of what is shared: its lines are listed with their own.
    val lines = Filters(from = month.atDay(1).toString(), to = month.atEndOfMonth().toString(), shared = householdId != null, householdId = householdId)
    block("total/${total.currency}", gap = false) {
        Column(Modifier.padding(horizontal = 4.dp)) {
            Text("${monthName(month)} · ${total.currency}", color = MaterialTheme.colorScheme.onSurfaceVariant)
            Text(total.leftToLive.text(), style = MaterialTheme.typography.displaySmall)
            val days = month.lengthOfMonth() - today.dayOfMonth + 1
            if (total.leftToLive.isNegative) Text(text(R.string.budget_ltl_negative), color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodyMedium)
            else if (month == YearMonth.from(today)) Text(
                text(R.string.m_ltl_perDay, "amount" to total.leftToLive.per(days).text(), "day" to month.lengthOfMonth()),
                color = MaterialTheme.colorScheme.primary, style = MaterialTheme.typography.bodyMedium,
            )
        }
    }
    block("sum/${total.currency}") {
        Column {
            SectionTitle(text(R.string.m_ltl_calculation))
            GroupCard {
                val income = text(R.string.budget_ltl_income)
                val spent = text(R.string.budget_ltl_spentOutside)
                ListRow(income, chevron = true, onClick = { navigator.open(Route.Lines(income, lines.copy(income = true))) }) { Amount(total.income, plus = true) }
                RowDivider()
                ListRow(text(R.string.budget_ltl_charges), chevron = true, onClick = { navigator.open(Route.Charges) }) { Amount(-total.charges.abs()) }
                RowDivider()
                ListRow(spent, chevron = true, onClick = { navigator.open(Route.Lines(spent, lines.copy(spending = true))) }) { Amount(-total.spentOutsideCharges) }
                RowDivider()
                ListRow(text(R.string.home_ltl_heading)) { Text(total.leftToLive.text(), style = MaterialTheme.typography.titleMedium) }
            }
        }
    }
}
