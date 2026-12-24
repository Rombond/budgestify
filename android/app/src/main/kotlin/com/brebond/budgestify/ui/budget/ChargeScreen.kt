package com.brebond.budgestify.ui.budget

import com.brebond.budgestify.ui.dayNow
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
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
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.ChargeAmount
import com.brebond.budgestify.api.models.DueItem
import com.brebond.budgestify.api.models.PriceChange
import com.brebond.budgestify.api.models.RecurringCharge
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.components.ActionIcon
import com.brebond.budgestify.ui.components.Amount
import com.brebond.budgestify.ui.components.Confirm
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.HistorySheet
import com.brebond.budgestify.ui.components.IconTile
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.SectionTitle
import com.brebond.budgestify.ui.components.Value
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.dayTitle
import com.brebond.budgestify.ui.home.label
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.transactions.DangerButton
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import java.time.LocalDate

/** [due]: what is or was to settle in the last months, then the next ones. */
private class ChargeData(val charge: RecurringCharge, val due: List<DueItem>)

private const val NEXT = 3

/** One Recurring charge: what it costs, its Due items, and what can be done with it. */
@Composable
fun ChargeScreen(id: String) {
    val navigator = LocalNavigator.current
    val act = rememberAct()
    val today = dayNow()
    var history by rememberSaveable { mutableStateOf(false) }
    var deleting by rememberSaveable { mutableStateOf(false) }
    val data = load("charge/$id/$today") { api ->
        coroutineScope {
            val items = async { api.recurring.listDueItems(today.minusMonths(3).toString(), today.plusMonths(6).toString(), chargeId = id).sortedBy { it.date } }
            val charge = api.recurring.getRecurringCharge(id)
            val (next, past) = items.await().partition { it.state == DueItem.State.UPCOMING }
            ChargeData(charge, past + next.take(NEXT))
        }
    }
    val charge = data.state.value?.charge
    LoadedPage(charge?.name ?: text(R.string.recurring_edit), data, actions = {
        if (charge != null) ActionIcon(R.drawable.ic_edit, text(R.string.accounts_edit)) { navigator.open(Route.EditCharge(id)) }
    }) { loaded ->
        val shown = loaded.charge
        block("head") { Head(shown) }
        shown.priceChange?.let { price ->
            block("price") {
                NewPrice(shown, price, !act.busy, { act(R.string.recurring_saved) { it.recurring.acceptPriceChange(id) } }) { act(R.string.recurring_price_ignored) { it.recurring.ignorePriceChange(id) } }
            }
        }
        block("facts") { Facts(shown) }
        block("due") {
            Column {
                SectionTitle(text(R.string.recurring_dueItems))
                if (loaded.due.isEmpty()) Footnote(text(R.string.m_charge_noDue))
                else Rows(loaded.due, inset = 16.dp) { item ->
                    ListRow(
                        dayTitle(LocalDate.parse(item.date), today), chevron = true, subtitle = if (item.state == DueItem.State.UPCOMING) null else text(item.state.label()),
                        subtitleColor = if (item.state == DueItem.State.OVERDUE) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                        onClick = { navigator.open(Route.Due(id, item.date)) },
                    ) { Amount(item.amount, plus = true) }
                }
            }
        }
        val amounts = shown.amounts.orEmpty()
        if (amounts.size > 1) block("amounts") {
            Column {
                SectionTitle(text(R.string.recurring_amounts_title))
                Rows(amounts.reversed(), inset = 16.dp) { AmountSince(it, today) }
            }
        }
        block("actions") {
            GroupCard {
                ListRow(text(R.string.history_title), chevron = true, onClick = { history = true })
                RowDivider()
                ListRow(text(if (shown.archived) R.string.recurring_unarchive else R.string.recurring_archive), onClick = {
                    act(if (shown.archived) R.string.recurring_unarchivedToast else R.string.recurring_archivedToast) { it.recurring.updateRecurringCharge(id, shown.input().copy(archived = !shown.archived)) }
                })
            }
        }
        block("delete") { DangerButton(text(R.string.recurring_delete)) { deleting = true } }
    }
    if (deleting && charge != null) Confirm(charge.name, text(R.string.recurring_confirmDelete), text(R.string.recurring_delete), { deleting = false }) {
        act(R.string.recurring_deleted, then = navigator.closing()) { it.recurring.deleteRecurringCharge(id) }
    }
    if (history) HistorySheet("charge/$id", { history = false }) { it.recurring.getRecurringChargeHistory(id) }
}

@Composable
private fun Head(charge: RecurringCharge) = Column(Modifier.fillMaxWidth().semantics(mergeDescendants = true) {}, horizontalAlignment = Alignment.CenterHorizontally) {
    IconTile(book.look(charge.categoryId), 64.dp)
    Spacer(Modifier.height(16.dp))
    Text(charge.currentAmount.text(plus = true), style = MaterialTheme.typography.displaySmall, textAlign = TextAlign.Center)
    Text(charge.schedule.text(), style = MaterialTheme.typography.titleMedium, textAlign = TextAlign.Center)
    if (charge.archived) Text(text(R.string.recurring_archived), color = MaterialTheme.colorScheme.onSurfaceVariant)
}

/** The last payments were not of the amount planned. */
@Composable
private fun NewPrice(charge: RecurringCharge, price: PriceChange, enabled: Boolean, onTake: () -> Unit, onIgnore: () -> Unit) = GroupCard(color = MaterialTheme.colorScheme.primaryContainer) {
    Column(Modifier.padding(16.dp)) {
        val ink = MaterialTheme.colorScheme.onPrimaryContainer
        Text(text(R.string.recurring_price_changed, "now" to price.amount.text(), "before" to charge.currentAmount.text(), "date" to shortDate(LocalDate.parse(price.since))), color = ink, style = MaterialTheme.typography.titleMedium)
        Text(text(if (price.yearly.isNegative) R.string.recurring_price_more else R.string.recurring_price_less, "amount" to price.yearly.abs().text()), color = ink, style = MaterialTheme.typography.bodyMedium)
        Spacer(Modifier.height(12.dp))
        Button(onTake, Modifier.fillMaxWidth().heightIn(min = 48.dp), enabled) { Text(text(R.string.recurring_price_update)) }
        TextButton(onIgnore, Modifier.fillMaxWidth().heightIn(min = 48.dp), enabled) { Text(text(R.string.recurring_price_ignore)) }
    }
}

@Composable
private fun Facts(charge: RecurringCharge) {
    val navigator = LocalNavigator.current
    GroupCard {
        ListRow(text(R.string.tx_field_category), label = true) { Value(book.category(charge.categoryId)?.path ?: text(R.string.tx_noCategory)) }
        RowDivider()
        ListRow(text(R.string.tx_field_account), label = true) {
            Value(if (charge.accountId == null) text(R.string.recurring_noAccount) else book.account(charge.accountId)?.name ?: text(R.string.tx_otherMemberAccount))
        }
        val monthly = charge.monthlySetAside
        if (charge.setAside == true && monthly != null) {
            RowDivider()
            ListRow(text(R.string.m_charge_setAside)) { Amount(monthly.abs()) }
        }
        val household = book.household(charge.householdId)
        if (charge.shared && household != null) {
            RowDivider()
            ListRow(text(R.string.split_title), chevron = true, label = true, onClick = { navigator.open(Route.Split(household.id, chargeId = charge.id)) }) { Value(household.name) }
        }
    }
}

@Composable
private fun AmountSince(step: ChargeAmount, today: LocalDate) {
    val from = step.from?.let(LocalDate::parse)
    ListRow(
        if (from == null) text(R.string.m_charge_amountFirst) else text(R.string.m_charge_amountFrom, "date" to shortDate(from)),
        subtitle = if (from != null && from > today) text(R.string.recurring_upcoming) else null,
    ) { Amount(step.amount, plus = true) }
}
