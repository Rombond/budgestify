package com.brebond.budgestify.ui.transactions

import com.brebond.budgestify.ui.dayNow
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.brebond.budgestify.R
import com.brebond.budgestify.app.graph
import com.brebond.budgestify.offline.WaitingEntry
import com.brebond.budgestify.ui.TRANSFER
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.components.AccountSheet
import com.brebond.budgestify.ui.components.Amount
import com.brebond.budgestify.ui.components.CategorySheet
import com.brebond.budgestify.ui.components.Choice
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.Confirm
import com.brebond.budgestify.ui.components.DateDialog
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.GroupTitle
import com.brebond.budgestify.ui.components.IconTile
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.MainButton
import com.brebond.budgestify.ui.components.MenuTile
import com.brebond.budgestify.ui.components.PickRow
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.SwitchRow
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.refusal
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import kotlinx.coroutines.flow.emptyFlow
import kotlinx.coroutines.launch
import kotlinx.serialization.json.Json
import java.time.LocalDate

val FiltersSaver = Saver<Filters, String>({ Json.encodeToString(it) }, { Json.decodeFromString<Filters>(it) })

private enum class Period { ALL, MONTH, QUARTER, YEAR, DATES }

private fun Period.start(today: LocalDate): LocalDate? = when (this) {
    Period.MONTH -> today.withDayOfMonth(1)
    Period.QUARTER -> today.minusMonths(3)
    Period.YEAR -> today.withDayOfYear(1)
    else -> null
}

private enum class FilterPick { ACCOUNT, CATEGORY, TAG, FROM, TO }

@Composable
fun FilterSheet(filters: Filters, start: Filters, onClose: () -> Unit, onApply: (Filters) -> Unit) {
    val today = dayNow()
    var wanted by rememberSaveable(stateSaver = FiltersSaver) { mutableStateOf(filters) }
    var period by rememberSaveable {
        mutableStateOf(
            if (filters.from == null && filters.to == null) Period.ALL
            else Period.entries.firstOrNull { filters.to == null && it.start(today)?.toString() == filters.from } ?: Period.DATES,
        )
    }
    var picking by rememberSaveable { mutableStateOf<FilterPick?>(null) }
    val tags = load("tags") { it.ledger.listTags() }.state.value.orEmpty()
    ChoiceSheet(text(R.string.m_tx_filters), onClose) {
        Column {
            GroupTitle(text(R.string.networth_range))
            Choice(
                listOf(Period.ALL to text(R.string.networth_period_all), Period.MONTH to text(R.string.m_filter_month), Period.QUARTER to text(R.string.m_filter_quarter), Period.YEAR to text(R.string.m_filter_year), Period.DATES to text(R.string.m_filter_dates)),
                period,
            ) {
                period = it
                if (it != Period.DATES) wanted = wanted.copy(from = it.start(today)?.toString(), to = null)
            }
        }
        if (period == Period.DATES) GroupCard {
            PickRow(text(R.string.tx_filter_from), wanted.from?.let { shortDate(LocalDate.parse(it)) }.orEmpty()) { picking = FilterPick.FROM }
            RowDivider()
            PickRow(text(R.string.tx_filter_to), wanted.to?.let { shortDate(LocalDate.parse(it)) }.orEmpty()) { picking = FilterPick.TO }
        }
        Column {
            GroupTitle(text(R.string.m_filter_what))
            GroupCard {
                PickRow(text(R.string.tx_field_account), book.account(wanted.accountId)?.name ?: text(R.string.m_filter_allAccounts)) { picking = FilterPick.ACCOUNT }
                RowDivider()
                PickRow(text(R.string.tx_field_category), book.category(wanted.categoryId)?.let { listOfNotNull(it.name, book.household(it.category.householdId)?.name).joinToString(" · ") } ?: text(R.string.m_tx_all)) { picking = FilterPick.CATEGORY }
                RowDivider()
                PickRow(text(R.string.tx_filter_tag), wanted.tag?.let { "#$it" } ?: text(R.string.m_filter_noTag)) { picking = FilterPick.TAG }
            }
        }
        Column {
            GroupTitle(text(R.string.m_filter_only))
            GroupCard {
                SwitchRow(text(R.string.tx_filter_uncategorised), wanted.uncategorised) { wanted = wanted.copy(uncategorised = it) }
                RowDivider()
                SwitchRow(text(R.string.m_tx_sharedOnly), wanted.shared) { wanted = wanted.copy(shared = it) }
                RowDivider()
                SwitchRow(text(R.string.m_tx_income), wanted.income) { wanted = wanted.copy(income = it, spending = false) }
                RowDivider()
                SwitchRow(text(R.string.m_tx_spending), wanted.spending) { wanted = wanted.copy(spending = it, income = false) }
            }
        }
        Column {
            val backwards = wanted.from != null && wanted.to != null && wanted.from!! > wanted.to!!
            if (backwards) Text(text(R.string.tx_filter_badRange), Modifier.padding(8.dp).semantics { liveRegion = LiveRegionMode.Polite }, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodyMedium)
            MainButton(text(R.string.tx_filter_apply), { onApply(wanted) }, enabled = !backwards)
            TextButton({ onApply(start.copy(text = filters.text)) }, Modifier.fillMaxWidth().heightIn(min = 48.dp)) { Text(text(R.string.m_filter_clearAll)) }
        }
    }
    val close = { picking = null }
    val known = book
    when (picking) {
        FilterPick.ACCOUNT -> AccountSheet(book.accounts, wanted.accountId, close, all = text(R.string.tx_filter_allAccounts)) { account ->
            // A joint Account only has the categories of its Household.
            val home = account?.householdId
            wanted = wanted.copy(accountId = account?.id, categoryId = wanted.categoryId.takeIf { home == null || known.categories(home)[it] != null })
        }
        // A line shared from a personal Account has a category of the Household: without a joint Account, all of them.
        FilterPick.CATEGORY -> CategorySheet(book.account(wanted.accountId)?.householdId, wanted.categoryId, close, all = text(R.string.tx_filter_allCategories), others = if (book.account(wanted.accountId)?.householdId == null) book.households else emptyList()) { wanted = wanted.copy(categoryId = it) }
        FilterPick.TAG -> ChoiceSheet(text(R.string.tx_filter_tag), close) {
            Rows(listOf<String?>(null) + tags, inset = 16.dp) { tag -> ListRow(if (tag == null) text(R.string.tx_filter_allTags) else "#$tag", onClick = { wanted = wanted.copy(tag = tag); close() }) }
        }
        FilterPick.FROM -> DateDialog(wanted.from?.let(LocalDate::parse) ?: today, close) { wanted = wanted.copy(from = it.toString()) }
        FilterPick.TO -> DateDialog(wanted.to?.let(LocalDate::parse) ?: today, close) { wanted = wanted.copy(to = it.toString()) }
        null -> {}
    }
}

/** What was typed offline and still has to reach the server; the refused ones wait for a correction. */
@Composable
fun WaitingEntries() {
    val graph = graph()
    val owner = graph.signedIn?.owner
    val entries by remember(owner) { owner?.let(graph.outbox::entries) ?: emptyFlow() }.collectAsStateWithLifecycle(emptyList())
    val elsewhere by remember(owner) { owner?.let(graph.outbox::entriesElsewhere) ?: emptyFlow() }.collectAsStateWithLifecycle(emptyList())
    var asking by remember { mutableStateOf<WaitingEntry?>(null) }
    if (owner != null && elsewhere.isNotEmpty()) Elsewhere(elsewhere, owner)
    if (entries.isEmpty()) return
    Column {
        GroupTitle(text(R.string.m_waiting_title))
        Rows(entries) { entry ->
            val line = entry.transaction
            val refused = entry.refusal
            ListRow(
                (line?.description ?: entry.transfer?.description)?.ifBlank { null } ?: text(if (line == null) R.string.tx_transfer else R.string.tx_noDescription),
                subtitle = text(if (refused != null) refusal(refused) else R.string.m_waiting_later),
                subtitleColor = if (refused != null) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                leading = { IconTile(if (line == null) TRANSFER else book.look(line.categoryId)) },
                onClick = { asking = entry },
            ) { Amount(line?.amount ?: entry.transfer!!.amount, plus = line != null) }
        }
    }
    val navigator = LocalNavigator.current
    var deleting by remember { mutableStateOf<WaitingEntry?>(null) }
    asking?.let { entry ->
        ChoiceSheet(text(R.string.m_waiting_title), { asking = null }) {
            GroupCard {
                // Sent without an answer: the server may have it, so it can only be sent again as it is.
                if (!entry.maybeRecorded) {
                    ListRow(text(R.string.accounts_edit), onClick = { asking = null; navigator.open(Route.NewTransaction(waiting = entry.key)) })
                    RowDivider()
                }
                ListRow(text(R.string.m_waiting_now), onClick = { asking = null; graph.scope.launch { graph.sendWaiting() } })
                RowDivider()
                ListRow(text(R.string.tx_delete), titleColor = MaterialTheme.colorScheme.error, onClick = { asking = null; deleting = entry })
            }
        }
    }
    deleting?.let { entry ->
        Confirm(text(R.string.m_tx_deleteTitle), text(if (entry.maybeRecorded) R.string.m_waiting_deleteMaybe else R.string.m_waiting_deleteBody), text(R.string.tx_delete), { deleting = null }) {
            graph.scope.launch { graph.outbox.delete(entry.key) }
        }
    }
}

/** Typed when the same server, or a copy of it, was reached at another address: never sent on their own to this one. */
@Composable
private fun Elsewhere(entries: List<WaitingEntry>, owner: String) {
    val graph = graph()
    val act = rememberAct()
    GroupCard(Modifier.padding(bottom = 16.dp)) {
        Column(Modifier.padding(16.dp)) {
            Row(horizontalArrangement = Arrangement.spacedBy(16.dp), verticalAlignment = Alignment.CenterVertically) {
                MenuTile(R.drawable.ic_inbox, Hue.ORANGE)
                Column(Modifier.weight(1f)) {
                    Text(text(R.string.m_waiting_elsewhere, "count" to entries.size, "address" to entries.first().server.substringAfter("://")), style = MaterialTheme.typography.bodyLarge)
                    Text(text(R.string.m_waiting_elsewhereHint), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
            TextButton({ act.run({ graph.outbox.bring(owner) }) { graph.scope.launch { graph.sendWaiting() } } }, Modifier.align(Alignment.End).heightIn(min = 48.dp), !act.busy) { Text(text(R.string.m_waiting_bring)) }
        }
    }
}
