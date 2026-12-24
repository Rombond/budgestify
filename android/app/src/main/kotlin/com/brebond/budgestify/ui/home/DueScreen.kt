package com.brebond.budgestify.ui.home

import com.brebond.budgestify.ui.dayNow
import androidx.annotation.StringRes
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.apis.LedgerApi.OwnerListTransactions
import com.brebond.budgestify.api.apis.LedgerApi.SignListTransactions
import com.brebond.budgestify.api.models.DueItem
import com.brebond.budgestify.api.models.MatchRequest
import com.brebond.budgestify.api.models.MatchSuggestion
import com.brebond.budgestify.api.models.RecurringCharge
import com.brebond.budgestify.api.models.Transaction
import com.brebond.budgestify.session.Api
import com.brebond.budgestify.ui.Book
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.IconTile
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.SectionTitle
import com.brebond.budgestify.ui.components.TransactionRow
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.fullDate
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import java.time.LocalDate

/** [charge], [suggestions] and [recent], the other lines that could settle it, only while there is something to settle. */
private class DueData(val item: DueItem?, val paid: Transaction? = null, val charge: RecurringCharge? = null, val suggestions: List<MatchSuggestion> = emptyList(), val recent: List<Transaction> = emptyList())

@StringRes
fun DueItem.State.label(): Int = when (this) {
    DueItem.State.OVERDUE -> R.string.due_state_overdue
    DueItem.State.MATCHED -> R.string.due_state_matched
    DueItem.State.SKIPPED -> R.string.due_state_skipped
    DueItem.State.DUE -> R.string.due_state_due
    else -> R.string.due_state_upcoming
}

private suspend fun Api.toSettle(item: DueItem): DueData = coroutineScope {
    val suggested = async { recurring.listDueItemSuggestions(item.chargeId, item.date) }
    val charge = recurring.getRecurringCharge(item.chargeId)
    val around = ledger.listTransactions(
        householdId = charge.householdId.takeIf { charge.shared }, owner = if (charge.shared) OwnerListTransactions.SHARED else OwnerListTransactions.ME,
        sign = if (item.amount.isNegative) SignListTransactions.OUT else SignListTransactions.IN,
        from = LocalDate.parse(item.date).minusDays(14).toString(), to = LocalDate.parse(item.graceEnd).plusDays(14).toString(), limit = 200,
    ).transactions
    val suggestions = suggested.await()
    val known = suggestions.map { it.transaction.id }.toSet()
    DueData(item, charge = charge, suggestions = suggestions, recent = around.filter { it.id !in known && it.canSettle(item, charge) })
}

/** Same owner, currency and direction as the charge, and not a Transfer: the server refuses the others. */
private fun Transaction.canSettle(item: DueItem, charge: RecurringCharge) =
    amount.currency == item.amount.currency && amount.isNegative == item.amount.isNegative && transferId == null &&
        if (charge.shared) shared && householdId == charge.householdId else !shared && ownerUserId == charge.ownerUserId

/** One date of a Recurring charge: which Transaction settles it, or that it will not be paid this time. */
@Composable
fun DueScreen(route: Route.Due) {
    val navigator = LocalNavigator.current
    val act = rememberAct()
    val data = load("due-item/$route") { api ->
        val item = api.recurring.listDueItems(route.date, route.date, chargeId = route.chargeId).firstOrNull { it.date == route.date }
        val paid = item?.transactionId?.let { api.ledger.getTransaction(it) }
        if (item == null || paid != null || item.state == DueItem.State.SKIPPED || item.state == DueItem.State.MATCHED) DueData(item, paid) else api.toSettle(item)
    }
    val state = data.state.value?.item?.state
    val settle = { line: Transaction -> act(R.string.due_matched, undo = { it.recurring.unmatchDueItem(route.chargeId, route.date) }) { it.recurring.matchDueItem(route.chargeId, route.date, MatchRequest(line.id)) } }
    LoadedPage(data.state.value?.item?.chargeName ?: text(R.string.due_title), data) { due ->
        val item = due.item ?: return@LoadedPage block("gone") { Footnote(text(R.string.due_empty)) }
        block("head") {
            Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
                IconTile(book.look(book.charge(item.chargeId)?.categoryId), 64.dp)
                Spacer(Modifier.height(16.dp))
                Text(item.amount.text(plus = true), style = MaterialTheme.typography.displaySmall)
                Text(fullDate(LocalDate.parse(item.date)), style = MaterialTheme.typography.titleMedium, textAlign = TextAlign.Center)
                Text("${text(item.state.label())} · ${text(R.string.due_graceEnd, "date" to shortDate(LocalDate.parse(item.graceEnd)))}", color = if (item.state == DueItem.State.OVERDUE) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        due.paid?.let { line ->
            block("paid") {
                Column {
                    SectionTitle(text(R.string.m_due_paidBy))
                    Rows(listOf(line)) { TransactionRow(it, about = shortDate(LocalDate.parse(it.date)), note = null) { navigator.open(Route.TransactionDetail(it.id)) } }
                }
            }
        }
        if (item.state != DueItem.State.MATCHED && item.state != DueItem.State.SKIPPED) block("match") {
            Column {
                SectionTitle(text(R.string.m_due_which))
                if (due.suggestions.isEmpty()) Footnote(text(R.string.due_noSuggestions))
                else Rows(due.suggestions) { found -> Candidate(found.transaction, settle) }
                Spacer(Modifier.height(8.dp))
                val known = book
                GroupCard {
                    ListRow(text(R.string.m_due_add), chevron = true, leading = { Icon(painterResource(R.drawable.ic_add), null, tint = MaterialTheme.colorScheme.primary) }, onClick = { navigator.open(item.asTransaction(due.charge, known)) })
                }
                Footnote(text(R.string.m_due_how))
            }
        }
        if (due.recent.isNotEmpty()) block("recent") {
            Column {
                SectionTitle(text(R.string.due_recent))
                Rows(due.recent) { Candidate(it, settle) }
            }
        }
        block("actions") {
            GroupCard {
                when (state) {
                    DueItem.State.MATCHED -> ListRow(text(R.string.due_unmatch), onClick = { act(R.string.due_unmatched) { it.recurring.unmatchDueItem(route.chargeId, route.date) } })
                    DueItem.State.SKIPPED -> ListRow(text(R.string.due_unskip), onClick = { act(R.string.due_unskipped) { it.recurring.unskipDueItem(route.chargeId, route.date) } })
                    else -> ListRow(text(R.string.m_due_skip), onClick = { act(R.string.due_skipped, undo = { it.recurring.unskipDueItem(route.chargeId, route.date) }) { it.recurring.skipDueItem(route.chargeId, route.date) } })
                }
                val charge = Route.ChargeDetail(route.chargeId)
                // Opened from it, the way back leads there.
                if (charge !in navigator.stack) {
                    RowDivider()
                    ListRow(text(R.string.m_due_charge), chevron = true, onClick = { navigator.open(charge) })
                }
            }
        }
    }
}

@Composable
private fun Candidate(line: Transaction, onPick: (Transaction) -> Unit) = TransactionRow(line, about = shortDate(LocalDate.parse(line.date)), note = null) { onPick(line) }

/** What the Due item says, to correct before saving. */
private fun DueItem.asTransaction(charge: RecurringCharge?, book: Book) = Route.NewTransaction(
    accountId = charge?.accountId?.takeIf { id -> book.openAccounts.any { it.id == id } }, householdId = charge?.householdId?.takeIf { charge.shared && book.account(charge.accountId)?.householdId == null },
    description = chargeName, amount = amount, date = minOf(LocalDate.parse(date), dayNow()).toString(), categoryId = charge?.categoryId,
)
