package com.brebond.budgestify.ui.transactions

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.apis.LedgerApi.OwnerListTransactions
import com.brebond.budgestify.api.apis.LedgerApi.SignListTransactions
import com.brebond.budgestify.api.models.PendingLine
import com.brebond.budgestify.api.models.Transaction
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.session.Api
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.components.ActionIcon
import com.brebond.budgestify.ui.components.Amount
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.GroupTitle
import com.brebond.budgestify.ui.components.IconTile
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.Message
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.Value
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.dayTitle
import com.brebond.budgestify.ui.home.AccountButton
import com.brebond.budgestify.ui.home.AddButton
import com.brebond.budgestify.ui.keeping
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import com.brebond.budgestify.ui.theme.LocalPalette
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.serialization.Serializable
import java.time.LocalDate

/** What the list shows. Kept through rotation and process death as it is. */
@Serializable
data class Filters(
    val text: String = "",
    val accountId: String? = null,
    val categoryId: String? = null,
    val tag: String? = null,
    val from: String? = null,
    val to: String? = null,
    val uncategorised: Boolean = false,
    val shared: Boolean = false,
    val income: Boolean = false,
    val spending: Boolean = false,
    /** Only what counts for the User: their own lines and Personal charges. */
    val mine: Boolean = false,
    /** Only what is on this Household: with [shared], what its figures count. */
    val householdId: String? = null,
) {
    val isEmpty get() = this == Filters()

    suspend fun page(api: Api, cursor: String?) = api.ledger.listTransactions(
        accountId = accountId, categoryId = categoryId, householdId = householdId, q = text.ifBlank { null }, tag = tag, from = from, to = to,
        owner = if (shared) OwnerListTransactions.SHARED else if (mine) OwnerListTransactions.ME else null,
        sign = if (income) SignListTransactions.IN else if (spending) SignListTransactions.OUT else null,
        // Money that only changes Account is neither.
        excludeTransfers = true.takeIf { income || spending },
        uncategorised = true.takeIf { uncategorised }, cursor = cursor, limit = PAGE,
    )
}

private const val PAGE = 50

private class Lines(val transactions: List<Transaction>, val more: Boolean, val uncategorised: String?, val pending: List<PendingLine>)

/** The whole list; with [title], what is behind a figure of another page: [start], which can be narrowed further. */
@Composable
fun TransactionsScreen(title: String? = null, start: Filters = Filters()) {
    val navigator = LocalNavigator.current
    var filters by rememberSaveable(stateSaver = FiltersSaver) { mutableStateOf(start) }
    var typed by rememberSaveable { mutableStateOf("") }
    var choosing by rememberSaveable { mutableStateOf(false) }
    var opened by rememberSaveable { mutableStateOf<String?>(null) }
    var asked by rememberSaveable { mutableStateOf<Pair<String, Asking>?>(null) }
    var selected by rememberSaveable(stateSaver = SelectionSaver) { mutableStateOf(null) }
    var pages by rememberSaveable(filters) { mutableIntStateOf(1) }
    val narrow = { wanted: Filters ->
        // Other lines are shown: what was selected is out of sight.
        if (wanted != filters && selected != null) selected = emptySet()
        filters = wanted
    }
    LaunchedEffect(typed) {
        delay(300)
        narrow(filters.copy(text = typed.trim()))
    }
    val act = rememberAct()
    val outcome = act.outcome
    LaunchedEffect(outcome) {
        if (outcome?.attempt != SELECTION) return@LaunchedEffect
        act.outcome = null
        selected = null
    }
    BackHandler(selected != null) { selected = null }
    val lines = load("transactions/$filters/$pages") { api ->
        coroutineScope {
            // As many as the filter shows: the server's own count leaves out the Merchants seen once.
            val count = async { if (title != null) null else Filters(uncategorised = true).page(api, null).run { if (nextCursor != null) "$PAGE+" else "${transactions.size}".takeIf { transactions.isNotEmpty() } } }
            val pending = async {
                if (!filters.isEmpty) emptyList()
                else (listOf(null) + api.ledger.listHouseholds().map { it.id }).map { async { api.ledger.listPending(it) } }.awaitAll().flatten().sortedByDescending { it.date }
            }
            val read = paged(pages) { filters.page(api, it) }
            Lines(read.lines, read.more, count.await(), pending.await())
        }
    }.keeping()
    // Read again, the list may be shorter: only what is there is selected.
    val shown = lines.state.value?.transactions.orEmpty()
    val chosen = selected?.let { ids -> shown.filter { it.id in ids } }
    val full = chosen != null && chosen.size >= MOST_SELECTED
    LoadedPage(
        title ?: text(R.string.nav_transactions), lines, root = title == null,
        actions = {
            if (shown.any { it.selectable }) ActionIcon(R.drawable.ic_check_circle, text(R.string.tx_select_start)) { selected = emptySet() }
            if (title == null) { AddButton(); AccountButton() }
        },
        bar = chosen?.let {
            {
                val all = shown.filter { it.selectable }.take(MOST_SELECTED).map { it.id }.toSet()
                SelectionBar(it.size, all.isNotEmpty() && it.size == all.size, { on -> selected = if (on) all else emptySet() }) { selected = null }
            }
        },
        bottomBar = { if (chosen != null) SelectionActions(chosen) },
    ) { data ->
        block("search", gap = false) { Search(typed, { typed = it }) { choosing = true } }
        block("chips") { Chips(filters, start, data.uncategorised) { narrow(it); if (it == start) typed = "" } }
        if (title == null && chosen == null) block("waiting", gap = false) { WaitingEntries() }
        if (data.pending.isNotEmpty() && chosen == null) block("pending", gap = false) {
            Column {
                GroupTitle(text(R.string.tx_pending_title))
                Rows(data.pending) { line -> Pending(line) { opened = line.id } }
            }
        }
        val days = data.transactions.groupBy { it.date }.toList()
        days.forEachIndexed { index, (day, onDay) ->
            block(day, gap = false) {
                Column {
                    // The last day may go on in the next page: its total would be wrong.
                    val complete = !data.more || index < days.lastIndex
                    GroupTitle(dayTitle(LocalDate.parse(day)), trailing = if (complete) onDay.total()?.text() else null)
                    Rows(onDay) { line ->
                        val on = selected.orEmpty().contains(line.id)
                        if (chosen == null) SwipeLine(line, { asked = line.id to it }) { navigator.open(Route.TransactionDetail(line.id)) }
                        else SelectRow(line, on, line.selectable && (on || !full)) { yes -> selected = chosen.map { it.id }.toSet().let { if (yes) it + line.id else it - line.id } }
                    }
                }
            }
        }
        if (data.more) block("more") { LoadMore { pages++ } }
        if (data.transactions.isEmpty()) block("none") {
            if (filters == start) Message(R.drawable.ic_swap_horiz, Hue.GREEN, text(R.string.nav_transactions), text(R.string.tx_empty))
            else Message(
                R.drawable.ic_search, Hue.SLATE, if (filters.text.isEmpty()) text(R.string.m_tx_noneFiltered) else text(R.string.m_tx_noneFor, "text" to filters.text),
                text(R.string.m_tx_noneBody), text(R.string.m_tx_clear), { typed = ""; narrow(start) },
            )
        }
    }
    // Once posted it is a Transaction, and no longer here.
    lines.state.value?.pending?.firstOrNull { it.id == opened }?.let { PendingSheet(it) { opened = null } }
    asked?.let { (id, asking) ->
        lines.state.value?.transactions?.firstOrNull { it.id == id }?.let { line -> LineSheet(line, asking, onSelect = { selected = setOf(id) }) { what -> asked = what?.let { id to it } } }
    }
    if (choosing) FilterSheet(filters, start, { choosing = false }) { narrow(it); if (it == start) typed = ""; choosing = false }
}

/** What the day's lines add up to, Transfers left out; null when they are in several currencies. */
private fun List<Transaction>.total(): Money? {
    val counted = filter { it.transferId == null }.map { it.amount }
    return if (counted.isEmpty() || counted.distinctBy { it.currency }.size > 1) null else counted.reduce(Money::plus)
}

@Composable
private fun Search(value: String, onChange: (String) -> Unit, onFilters: () -> Unit) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        val field = LocalPalette.current.card
        OutlinedTextField(
            value, onChange, Modifier.weight(1f),
            placeholder = { Text(text(R.string.m_tx_search), softWrap = false, overflow = TextOverflow.Ellipsis) },
            leadingIcon = { Icon(painterResource(R.drawable.ic_search), null) },
            trailingIcon = if (value.isEmpty()) null else ({ ActionIcon(R.drawable.ic_cancel, text(R.string.tx_filter_clear)) { onChange("") } }),
            singleLine = true, shape = CircleShape,
            colors = OutlinedTextFieldDefaults.colors(unfocusedContainerColor = field, focusedContainerColor = field, unfocusedBorderColor = Color.Transparent),
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
        )
        ActionIcon(R.drawable.ic_tune, text(R.string.m_tx_filters), onFilters)
    }
}

@Composable
private fun Chips(filters: Filters, start: Filters, uncategorised: String?, onChange: (Filters) -> Unit) {
    val none = text(R.string.tx_filter_uncategorised)
    Row(Modifier.horizontalScroll(rememberScrollState()), Arrangement.spacedBy(8.dp)) {
        Chip(text(R.string.m_tx_all), filters == start) { onChange(start) }
        // Behind the figure of a category there is none.
        if (start.categoryId == null) Chip(if (uncategorised != null) "$none · $uncategorised" else none, filters.uncategorised) { onChange(filters.copy(uncategorised = !filters.uncategorised)) }
        Chip(text(R.string.m_tx_sharedOnly), filters.shared) { onChange(filters.copy(shared = !filters.shared)) }
        Chip(text(R.string.m_tx_income), filters.income) { onChange(filters.copy(income = !filters.income, spending = false)) }
        Chip(text(R.string.m_tx_spending), filters.spending) { onChange(filters.copy(spending = !filters.spending, income = false)) }
        filters.accountId?.let { id -> Chip(book.account(id)?.name.orEmpty(), true) { onChange(filters.copy(accountId = null)) } }
        filters.categoryId?.let { id -> Chip(book.category(id)?.name.orEmpty(), true) { onChange(filters.copy(categoryId = null)) } }
        filters.tag?.let { Chip("#$it", true) { onChange(filters.copy(tag = null)) } }
        if (filters.from != null || filters.to != null) {
            Chip(listOfNotNull(filters.from, filters.to).map { shortDate(LocalDate.parse(it)) }.joinToString(" – "), true) { onChange(filters.copy(from = null, to = null)) }
        }
    }
}

@Composable
private fun Chip(label: String, selected: Boolean, onClick: () -> Unit) = FilterChip(selected, onClick, { Text(label) }, shape = CircleShape)

@Composable
private fun Pending(line: PendingLine, onClick: () -> Unit) {
    ListRow(
        line.description, subtitle = "${shortDate(LocalDate.parse(line.date))} · ${book.account(line.accountId)?.name.orEmpty()}",
        leading = { IconTile(book.look(line.categoryId)) }, onClick = onClick,
    ) { Amount(line.amount, plus = true) }
}

/** A movement the bank announced and has not posted: what is known of it, and why nothing can be changed yet. */
@Composable
private fun PendingSheet(line: PendingLine, onClose: () -> Unit) = ChoiceSheet(text(R.string.tx_pending_title), onClose) {
    Column(Modifier.fillMaxWidth().semantics(mergeDescendants = true) {}, horizontalAlignment = Alignment.CenterHorizontally) {
        Text(line.amount.text(plus = true), style = MaterialTheme.typography.displaySmall, textAlign = TextAlign.Center)
        Text(line.description, style = MaterialTheme.typography.titleMedium, textAlign = TextAlign.Center)
    }
    Text(text(R.string.m_tx_pendingAbout), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
    GroupCard {
        ListRow(text(R.string.tx_field_date), label = true) { Value(dayTitle(LocalDate.parse(line.date))) }
        book.account(line.accountId)?.let {
            RowDivider()
            ListRow(text(R.string.tx_field_account), label = true) { Value(it.name) }
        }
        book.category(line.categoryId)?.let {
            RowDivider()
            ListRow(text(R.string.m_tx_pendingCategory), label = true) { Value(it.path) }
        }
    }
}
