package com.brebond.budgestify.ui.home

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.DueItem
import com.brebond.budgestify.api.models.MatchRequest
import com.brebond.budgestify.api.models.MatchSuggestion
import com.brebond.budgestify.api.models.Transaction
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
import java.time.LocalDate

private class DueData(val item: DueItem?, val suggestions: List<MatchSuggestion>, val paid: Transaction?)

/** One date of a Recurring charge: which Transaction settles it, or that it will not be paid this time. */
@Composable
fun DueScreen(route: Route.Due) {
    val navigator = LocalNavigator.current
    val act = rememberAct()
    val data = load("due-item/$route") { api ->
        val item = api.recurring.listDueItems(route.date, route.date, chargeId = route.chargeId).firstOrNull { it.date == route.date }
        val paid = item?.transactionId?.let { api.ledger.getTransaction(it) }
        DueData(item, if (item == null || paid != null || item.state == DueItem.State.SKIPPED) emptyList() else api.recurring.listDueItemSuggestions(route.chargeId, route.date), paid)
    }
    val state = data.state.value?.item?.state
    LoadedPage(data.state.value?.item?.chargeName ?: text(R.string.due_title), data) { due ->
        val item = due.item ?: return@LoadedPage block("gone") { Footnote(text(R.string.due_empty)) }
        block("head") {
            Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
                IconTile(book.look(book.charge(item.chargeId)?.categoryId), 64.dp)
                Spacer(Modifier.height(16.dp))
                Text(item.amount.text(plus = true), style = MaterialTheme.typography.displaySmall)
                Text(fullDate(LocalDate.parse(item.date)), style = MaterialTheme.typography.titleMedium, textAlign = TextAlign.Center)
                val label = when (item.state) {
                    DueItem.State.OVERDUE -> R.string.due_state_overdue
                    DueItem.State.MATCHED -> R.string.due_state_matched
                    DueItem.State.SKIPPED -> R.string.due_state_skipped
                    DueItem.State.DUE -> R.string.due_state_due
                    else -> R.string.due_state_upcoming
                }
                Text("${text(label)} · ${text(R.string.due_graceEnd, "date" to shortDate(LocalDate.parse(item.graceEnd)))}", color = if (item.state == DueItem.State.OVERDUE) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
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
                else Rows(due.suggestions) { found ->
                    TransactionRow(found.transaction, about = shortDate(LocalDate.parse(found.transaction.date)), note = null) {
                        act(R.string.due_matched, undo = { it.recurring.unmatchDueItem(route.chargeId, route.date) }) { it.recurring.matchDueItem(route.chargeId, route.date, MatchRequest(found.transaction.id)) }
                    }
                }
                Footnote(text(R.string.m_due_how))
            }
        }
        block("actions") {
            GroupCard {
                when (state) {
                    DueItem.State.MATCHED -> ListRow(text(R.string.due_unmatch), onClick = { act(R.string.due_unmatched) { it.recurring.unmatchDueItem(route.chargeId, route.date) } })
                    DueItem.State.SKIPPED -> ListRow(text(R.string.due_unskip), onClick = { act(R.string.due_unskipped) { it.recurring.unskipDueItem(route.chargeId, route.date) } })
                    else -> ListRow(text(R.string.m_due_skip), onClick = { act(R.string.due_skipped, undo = { it.recurring.unskipDueItem(route.chargeId, route.date) }) { it.recurring.skipDueItem(route.chargeId, route.date) } })
                }
                RowDivider()
                ListRow(text(R.string.m_due_charge), chevron = true, onClick = { navigator.open(Route.EditCharge(route.chargeId)) })
            }
        }
    }
}
