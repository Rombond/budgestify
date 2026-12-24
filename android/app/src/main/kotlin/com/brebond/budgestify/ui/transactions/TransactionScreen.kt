package com.brebond.budgestify.ui.transactions

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.DueItem
import com.brebond.budgestify.api.models.HouseholdKind
import com.brebond.budgestify.api.models.Transaction
import com.brebond.budgestify.api.models.TransactionSharing
import com.brebond.budgestify.session.ApiException
import com.brebond.budgestify.ui.TRANSFER
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.components.AccountSheet
import com.brebond.budgestify.ui.components.ActionIcon
import com.brebond.budgestify.ui.components.CategorySheet
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.HistorySheet
import com.brebond.budgestify.ui.components.IconTile
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.PickRow
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.TextDialog
import com.brebond.budgestify.ui.components.Value
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.components.isAutomatic
import com.brebond.budgestify.ui.components.rowTitle
import com.brebond.budgestify.ui.components.title
import com.brebond.budgestify.ui.household.splitKind
import com.brebond.budgestify.ui.fullDate
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.text
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import java.time.LocalDate

private class Details(val line: Transaction, val due: DueItem?, val sharing: TransactionSharing?)

private enum class Editing { ACCOUNT, CATEGORY, TAGS, NOTE, HISTORY, LINK, DELETE }

@Composable
fun TransactionScreen(id: String) {
    val navigator = LocalNavigator.current
    val act = rememberAct()
    var editing by rememberSaveable { mutableStateOf<Editing?>(null) }
    val details = load("transaction/$id") { api ->
        coroutineScope {
            val line = api.ledger.getTransaction(id)
            val day = LocalDate.parse(line.date)
            // A Due item is settled by a line near its date.
            val due = async { if (line.transferId != null) null else api.recurring.listDueItems(day.minusDays(60).toString(), day.plusDays(60).toString()).firstOrNull { it.transactionId == id } }
            val sharing = async {
                try {
                    if (line.shared) api.sharing.getTransactionSharing(id) else null
                } catch (_: ApiException) {
                    null
                }
            }
            Details(line, due.await(), sharing.await())
        }
    }
    LoadedPage(text(R.string.tx_title), details, actions = {
        if (details.state.value?.line?.transferId == null) ActionIcon(R.drawable.ic_edit, text(R.string.accounts_edit)) { navigator.open(Route.NewTransaction(transactionId = id)) }
    }) { data ->
        val line = data.line
        val transfer = line.transferId != null
        block("head") {
            Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
                IconTile(if (transfer) TRANSFER else book.look(line.categoryId), 64.dp)
                Spacer(Modifier.height(16.dp))
                Text(line.amount.text(plus = true), style = MaterialTheme.typography.displaySmall)
                Text(line.title(), style = MaterialTheme.typography.titleMedium, textAlign = TextAlign.Center)
                Text(fullDate(LocalDate.parse(line.date)), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        if (line.isAutomatic) block("auto") {
            GroupCard(color = MaterialTheme.colorScheme.primaryContainer) {
                Column(Modifier.padding(16.dp), Arrangement.spacedBy(12.dp)) {
                    Row(horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
                        Icon(painterResource(R.drawable.ic_auto_awesome), null, tint = MaterialTheme.colorScheme.primary)
                        Text(text(R.string.m_tx_filedAlone, "category" to (book.category(line.categoryId)?.path ?: text(R.string.tx_categoryElsewhere))), style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.onPrimaryContainer)
                    }
                    GoodOrChange({ act(R.string.tx_saved) { it.confirmCategory(line) } }, enabled = !act.busy) { editing = Editing.CATEGORY }
                }
            }
        }
        block("facts") {
            GroupCard {
                val account = book.account(line.accountId)
                // The server moves no line away from a joint Account.
                if (transfer || account == null || account.householdId != null) ListRow(text(R.string.tx_field_account)) { Value(account?.name ?: text(R.string.tx_otherMemberAccount)) }
                else PickRow(text(R.string.tx_field_account), account.name) { editing = Editing.ACCOUNT }
                if (!transfer) {
                    RowDivider()
                    PickRow(text(R.string.tx_field_category), line.categoryId?.let { book.category(it)?.path ?: text(R.string.tx_categoryElsewhere) } ?: text(R.string.tx_noCategory)) { editing = Editing.CATEGORY }
                    RowDivider()
                    PickRow(text(R.string.recurring_edit), data.due?.chargeName ?: text(R.string.m_none)) {
                        navigator.open(data.due?.let { Route.Due(it.chargeId, it.date) } ?: Route.EditCharge(transactionId = id))
                    }
                }
            }
        }
        if (!transfer) block("more") {
            GroupCard {
                val joint = book.account(line.accountId)?.householdId != null
                val mine = book.account(line.accountId) != null
                if (!joint && mine) for (household in book.shareable(line.householdId)) {
                    ShareRow(household, line.shared && line.householdId == household.id, !act.busy, leading = false) { on -> act.share(line, household.id.takeIf { on }) }
                    RowDivider()
                }
                val household = book.household(line.householdId)
                val charged = line.personalChargeUserId
                if (charged != null) {
                    ListRow(text(R.string.tx_personalChargeOf, "name" to (book.members[line.householdId]?.firstOrNull { it.userId == charged }?.displayName ?: "?")))
                    RowDivider()
                } else if (line.shared && household != null && (!joint || household.kind == HouseholdKind.TRIP)) {
                    // On the joint Account of a home nobody owes anybody: there is nothing to split.
                    val rule = data.sharing?.splitRule
                    PickRow(text(R.string.split_title), if (rule != null) splitKind(rule.kind) else text(R.string.m_split_usual)) { navigator.open(Route.Split(household.id, transactionId = id)) }
                    RowDivider()
                    val payer = book.members[household.id]?.firstOrNull { it.userId == data.sharing?.paidByMemberId }?.displayName
                    if (household.kind == HouseholdKind.TRIP && payer != null) {
                        ListRow(text(R.string.split_payer_label)) { Value(payer) }
                        RowDivider()
                    }
                }
                AddRow(text(R.string.tx_field_tags), line.tags.joinToString(" ") { "#$it" }) { editing = Editing.TAGS }
                RowDivider()
                AddRow(text(R.string.tx_field_note), line.note) { editing = Editing.NOTE }
            }
        } else if (line.tags.isNotEmpty() || line.note.isNotEmpty()) block("more") {
            // The server changes neither on a Transfer.
            GroupCard {
                if (line.tags.isNotEmpty()) Words(text(R.string.tx_field_tags), line.tags.joinToString(" ") { "#$it" })
                if (line.tags.isNotEmpty() && line.note.isNotEmpty()) RowDivider()
                if (line.note.isNotEmpty()) Words(text(R.string.tx_field_note), line.note)
            }
        }
        block("origin") {
            GroupCard {
                line.bankDescription?.let {
                    Words(text(R.string.m_tx_bankText), it)
                    RowDivider()
                }
                if (!transfer) {
                    ListRow(text(R.string.rules_fromTransaction), chevron = true, onClick = { navigator.open(Route.EditRule(householdId = line.householdId, merchantKey = line.merchantKey, transactionId = id)) })
                    RowDivider()
                    ListRow(text(R.string.tx_link_open), chevron = true, onClick = { editing = Editing.LINK })
                    RowDivider()
                } else {
                    ListRow(text(R.string.tx_unlinkTransfer), chevron = true, onClick = { act(R.string.tx_unlinked) { it.ledger.unlinkTransfer(id) } })
                    RowDivider()
                }
                ListRow(text(R.string.history_title), chevron = true, onClick = { editing = Editing.HISTORY })
            }
        }
        block("delete") { DangerButton(text(R.string.tx_delete)) { editing = Editing.DELETE } }
    }
    val line = details.state.value?.line ?: return
    val known = book
    val close = { editing = null }
    when (editing) {
        Editing.ACCOUNT -> AccountSheet(book.lineAccounts.filter { it.currency == line.amount.currency }, line.accountId, close) { account ->
            // The categories and the sharing are those of the Account's Household.
            val home = account!!.householdId
            act(R.string.tx_saved) { it.ledger.updateTransaction(id, line.input().copy(accountId = account.id, householdId = home ?: line.householdId, shared = home != null || line.shared, categoryId = known.sameCategory(line.categoryId, home ?: line.householdId))) }
        }
        Editing.CATEGORY -> CategorySheet(line.householdId, line.categoryId, close, income = !line.amount.isNegative, removable = true) { act.categorise(line, it) }
        Editing.TAGS -> TextDialog(text(R.string.tx_field_tags), line.tags.joinToString(", "), close, R.string.tx_saved, hint = text(R.string.tx_field_tagsHint), words = false) { api, typed ->
            api.ledger.updateTransaction(id, line.input().copy(tags = typed.split(',').map { tag -> tag.trim().removePrefix("#") }.filter(String::isNotEmpty)))
        }
        Editing.NOTE -> TextDialog(text(R.string.tx_field_note), line.note, close, R.string.tx_saved, lines = 3) { api, note -> api.ledger.updateTransaction(id, line.input().copy(note = note)) }
        Editing.HISTORY -> HistorySheet(id, close) { it.ledger.getTransactionHistory(id) }
        Editing.LINK -> LinkSheet(line, close, act)
        Editing.DELETE -> DeleteDialog(line, close, act, navigator.closing())
        null -> {}
    }
}

/** Something not there yet is an invitation to add it. */
@Composable
private fun AddRow(title: String, value: String, onClick: () -> Unit) =
    if (value.isNotEmpty()) PickRow(title, value, onClick = onClick)
    else ListRow(title, onClick = onClick) { Text(text(R.string.m_add), style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.primary) }

/** Shown whole, to read and to copy. */
@Composable
private fun Words(title: String, words: String) = Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp)) {
    Text(title, style = rowTitle)
    SelectionContainer { Text(words, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant) }
}

/** What was found for the User: agree in one tap, or choose something else. */
@Composable
fun GoodOrChange(onGood: () -> Unit, enabled: Boolean = true, change: String = text(R.string.m_tx_change), onChange: () -> Unit) {
    Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Button(onGood, Modifier.weight(1f).heightIn(min = 48.dp), enabled) { Text(text(R.string.m_tx_good)) }
        androidx.compose.material3.FilledTonalButton(onChange, Modifier.weight(1f).heightIn(min = 48.dp), enabled, colors = androidx.compose.material3.ButtonDefaults.filledTonalButtonColors(MaterialTheme.colorScheme.surface, MaterialTheme.colorScheme.primary)) { Text(change) }
    }
}

@Composable
fun DangerButton(label: String, onClick: () -> Unit) = GroupCard {
    TextButton(onClick, Modifier.fillMaxWidth().heightIn(min = 56.dp)) { Text(label, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.titleMedium) }
}
