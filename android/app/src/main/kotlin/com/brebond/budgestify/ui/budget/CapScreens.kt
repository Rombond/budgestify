package com.brebond.budgestify.ui.budget

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.apis.LedgerApi.OwnerListTransactions
import com.brebond.budgestify.api.models.CapInput
import com.brebond.budgestify.api.models.CapStatus
import com.brebond.budgestify.api.models.CategoryKind
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.canManage
import com.brebond.budgestify.ui.components.AmountField
import com.brebond.budgestify.ui.components.Bar
import com.brebond.budgestify.ui.components.BarChart
import com.brebond.budgestify.ui.components.CategorySheet
import com.brebond.budgestify.ui.components.Choice
import com.brebond.budgestify.ui.components.Confirm
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.FormPage
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.HistorySheet
import com.brebond.budgestify.ui.components.IconTile
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.PickRow
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.SectionTitle
import com.brebond.budgestify.ui.components.TransactionRow
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.dateInside
import com.brebond.budgestify.ui.dayShort
import com.brebond.budgestify.ui.decimalSeparator
import com.brebond.budgestify.ui.keeping
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.rememberChanged
import com.brebond.budgestify.ui.rememberTyped
import com.brebond.budgestify.ui.shortMonth
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.transactions.DangerButton
import com.brebond.budgestify.ui.transactions.LoadMore
import com.brebond.budgestify.ui.transactions.Paged
import com.brebond.budgestify.ui.transactions.paged
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import java.time.LocalDate
import java.time.YearMonth

private class CapData(val months: List<Pair<YearMonth, CapStatus?>>, val inside: Paged)

@Composable
fun CapScreen(route: Route.CapDetail) {
    val navigator = LocalNavigator.current
    val act = rememberAct()
    val month = YearMonth.parse(route.month)
    val householdId = LocalBook.current.state.value?.category(route.categoryId)?.category?.householdId
    val editable = LocalBook.current.state.value?.canManage(householdId) == true
    var removing by rememberSaveable { mutableStateOf(false) }
    var history by rememberSaveable { mutableStateOf(false) }
    var pages by rememberSaveable { mutableIntStateOf(1) }
    // Known once the book is read: what was found without it is not about this Cap.
    val data = key(householdId) {
        // Only what the Cap counts.
        val owner = if (householdId == null) OwnerListTransactions.ME else OwnerListTransactions.SHARED
        load("cap/$route/$householdId/$pages") { api ->
            coroutineScope {
                val months = (5L downTo 0L).map { month.minusMonths(it) }
                val status = months.map { async { it to api.budget.getCapStatus(it.toString(), householdId).statuses.firstOrNull { status -> status.categoryId == route.categoryId } } }
                val lines = async { paged(pages) { api.ledger.listTransactions(householdId = householdId, categoryId = route.categoryId, owner = owner, from = month.atDay(1).toString(), to = month.atEndOfMonth().toString(), excludeTransfers = true, cursor = it, limit = 100) } }
                CapData(status.awaitAll(), lines.await())
            }
        }.keeping()
    }
    LoadedPage(LocalBook.current.state.value?.category(route.categoryId)?.name ?: text(R.string.budget_caps_heading), data) { cap ->
        val now = cap.months.last().second
        block("head") {
            val look = book.look(route.categoryId)
            Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
                IconTile(look, 64.dp)
                Spacer(Modifier.height(16.dp))
                if (now == null) Text(text(R.string.budget_caps_none), style = MaterialTheme.typography.headlineMedium)
                else {
                    val color = if (now.over) MaterialTheme.colorScheme.error else look.hue.colors.solid
                    Text(
                        if (now.over) text(R.string.budget_caps_overBy, "amount" to now.remaining.abs().text()) else text(R.string.budget_caps_remaining, "amount" to now.remaining.text()),
                        style = MaterialTheme.typography.displaySmall, textAlign = TextAlign.Center, color = if (now.over) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onBackground,
                    )
                    Text(text(R.string.m_cap_inMonth, "spent" to now.spent.text(), "cap" to now.cap.text(), "month" to dateInside(month.atDay(1), "LLLL")), color = MaterialTheme.colorScheme.onSurfaceVariant)
                    Spacer(Modifier.height(16.dp))
                    Bar(now.spent.shareOf(now.cap), color, height = 12.dp)
                }
            }
        }
        if (cap.months.count { it.second != null } > 1) block("months") {
            GroupCard {
                Text(text(R.string.m_cap_sixMonths), Modifier.padding(start = 16.dp, top = 16.dp), style = MaterialTheme.typography.titleMedium)
                BarChart(
                    cap.months.map { (month, status) -> Triple(shortMonth(month), status?.spent?.minor ?: 0, status?.spent?.text() ?: "—") },
                    MaterialTheme.colorScheme.primary.copy(alpha = 0.3f), book.look(route.categoryId).hue.colors.solid, Modifier.padding(16.dp),
                )
            }
        }
        block("lines") {
            Column {
                SectionTitle(text(R.string.m_cap_inside))
                if (cap.inside.lines.isEmpty()) Footnote(text(R.string.m_cap_nothing))
                else Rows(cap.inside.lines) { line -> TransactionRow(line, about = dayShort(LocalDate.parse(line.date)), note = null) { navigator.open(Route.TransactionDetail(line.id)) } }
            }
        }
        if (cap.inside.more) block("more") { LoadMore { pages++ } }
        if (now != null || editable) block("history") { GroupCard { ListRow(text(R.string.budget_caps_history), chevron = true, onClick = { history = true }) } }
        if (editable) block("edit") {
            Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
                FilledTonalButton({ navigator.open(Route.NewCap(route.month, route.categoryId)) }, Modifier.fillMaxWidth().heightIn(min = 56.dp)) {
                    Text(text(if (now == null) R.string.budget_caps_set else R.string.m_cap_edit), style = MaterialTheme.typography.titleMedium)
                }
                if (now != null) DangerButton(text(R.string.budget_caps_remove)) { removing = true }
            }
        } else block("admins") { Footnote(text(R.string.budget_caps_adminsOnly)) }
    }
    if (removing) Confirm(text(R.string.budget_caps_confirmRemove, "name" to (book.category(route.categoryId)?.name ?: "")), null, text(R.string.budget_caps_remove), { removing = false }) {
        act(R.string.budget_caps_removed, then = navigator.closing()) { it.budget.deleteCap(route.categoryId) }
    }
    if (history) HistorySheet("cap/${route.categoryId}", { history = false }) { it.budget.getCapHistory(route.categoryId) }
}

/** Sets the Cap of a category, chosen here when it is not known yet. */
@Composable
fun NewCapScreen(route: Route.NewCap) {
    val navigator = LocalNavigator.current
    val act = rememberAct()
    if (LocalBook.current.state.value == null) return
    val decimal = decimalSeparator(locale())
    val first = book.category(route.categoryId)?.category?.householdId
    var householdId by rememberTyped("householdId") { mutableStateOf(first) }
    var categoryId by rememberTyped("categoryId") { mutableStateOf(route.categoryId) }
    var choosing by rememberTyped("choosing") { mutableStateOf(false) }
    var typed by rememberTyped("typed") { mutableStateOf<String?>(null) }
    val report = load("caps/${route.month}/$householdId") { it.budget.getCapStatus(route.month, householdId) }.state.value
    val before = report?.caps?.firstOrNull { it.categoryId == categoryId }?.amount
    // Every Cap of a list is in one currency: the Household's, or that of the User's first Cap.
    val currency = report?.currency ?: book.household(householdId)?.referenceCurrency ?: book.usualCurrency
    val text = typed ?: before?.input(decimal).orEmpty()
    val amount = Money.parse(text, currency, decimal)?.takeIf { it.minor >= 0 }
    val save = { act(R.string.budget_caps_saved, then = navigator.closing()) { it.budget.putCap(categoryId!!, CapInput(amount!!)) } }
    FormPage(text(R.string.m_cap_title), text(R.string.common_save), save, amount != null && categoryId != null, act.busy, rememberChanged(typed, categoryId, householdId)) {
        val scopes = listOf<Pair<String?, String>>(null to text(R.string.balances_you)) + book.homes.filter { book.canManage(it.id) }.map { it.id to it.name }
        if (route.categoryId == null && scopes.size > 1) Choice(scopes, householdId) { householdId = it; categoryId = null }
        AmountField(text, { typed = it }, currency, text(R.string.budget_caps_amount, "currency" to currency), focused = route.categoryId != null)
        val category = book.category(categoryId)
        GroupCard {
            if (route.categoryId == null) PickRow(category?.path ?: text(R.string.review_pick), "", { IconTile(book.look(categoryId)) }) { choosing = true }
            else ListRow(category?.path.orEmpty(), leading = { IconTile(book.look(categoryId)) })
        }
        Footnote(text(R.string.m_cap_subtree))
    }
    if (choosing) CategorySheet(householdId, categoryId, { choosing = false }, kind = CategoryKind.EXPENSE) { categoryId = it }
}
