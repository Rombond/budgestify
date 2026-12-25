package com.brebond.budgestify.ui.wealth

import com.brebond.budgestify.ui.dayNow
import android.icu.text.ListFormatter
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.Account
import com.brebond.budgestify.api.models.AccountType
import com.brebond.budgestify.api.models.GetAccountProjection200Response
import com.brebond.budgestify.api.models.Operation
import com.brebond.budgestify.api.models.Transaction
import com.brebond.budgestify.api.models.Valuation
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.session.ApiException
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.canManage
import com.brebond.budgestify.ui.components.ActionIcon
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.HistorySheet
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.Notice
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.SectionTitle
import com.brebond.budgestify.ui.components.TransactionRow
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.components.largeText
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.transactions.Filters
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import java.time.LocalDate
import java.time.OffsetDateTime

private class AccountData(
    val account: Account, val lines: List<Transaction>, val past: List<Pair<LocalDate, Money>>,
    val valuation: Valuation?, val projection: GetAccountProjection200Response?, val operations: List<Operation>,
)

private enum class Showing { READ, HISTORY }

@Composable
fun AccountScreen(id: String) {
    val navigator = LocalNavigator.current
    var all by rememberSaveable { mutableStateOf(false) }
    var showing by rememberSaveable { mutableStateOf<Showing?>(null) }
    val manage = LocalBook.current.state.value?.let { it.account(id) != null && it.canManage(it.account(id)?.householdId) } == true
    val data = load("account/$id") { api ->
        coroutineScope {
            val today = dayNow()
            val from = today.minusMonths(3)
            val read = async { api.ledger.listTransactions(accountId = id, from = from.toString(), limit = 200) }
            val account = api.ledger.getAccount(id)
            val invested = account.type == AccountType.INVESTMENT
            val valuation = async { if (invested) api.portfolio.getAccountPortfolio(id) else null }
            val operations = async { if (invested) api.portfolio.listOperations(id).asReversed() else emptyList() }
            val projection = async {
                try {
                    if (invested || account.archived) null else api.ledger.getAccountProjection(id).takeIf { it.items.isNotEmpty() || it.points.size > 1 || it.overdue > 0 }
                } catch (_: ApiException) {
                    null // the page is complete without it
                }
            }
            val page = read.await()
            // Nothing in three months does not mean nothing at all.
            val lines = page.transactions.ifEmpty { api.ledger.listTransactions(accountId = id, limit = 5).transactions }.take(5)
            AccountData(account, lines, account.past(page, from, today), valuation.await(), projection.await(), operations.await())
        }
    }
    val shown = data.state.value?.account
    val invested = shown?.type == AccountType.INVESTMENT
    LoadedPage(shown?.name ?: text(R.string.tx_field_account), data, actions = {
        if (shown?.archived == false) {
            if (invested) ActionIcon(R.drawable.ic_add, text(R.string.m_op_new)) { navigator.open(Route.NewOperation(id)) }
            else ActionIcon(R.drawable.ic_add, text(R.string.tx_new)) { navigator.open(Route.NewTransaction(accountId = id)) }
        }
        if (manage) ActionIcon(R.drawable.ic_edit, text(R.string.accounts_edit)) { navigator.open(Route.EditAccount(id)) }
    }) { loaded ->
        val account = loaded.account
        val lines = loaded.lines
        val operations = loaded.operations
        val valuation = loaded.valuation?.takeIf { it.positions.isNotEmpty() }
        block("balance") {
            Column(Modifier.padding(horizontal = 4.dp)) {
                Text("${text(R.string.accounts_balance)} · ${account.currency}", color = MaterialTheme.colorScheme.onSurfaceVariant)
                Text(account.balance.text(), style = MaterialTheme.typography.displaySmall)
                Text(accountState(account), color = MaterialTheme.colorScheme.onSurfaceVariant)
                if (!account.archived) silentSince(account)?.let { Text(it, color = MaterialTheme.colorScheme.error) }
                if (valuation != null) ValuationNotes(valuation)
            }
        }
        val unvalued = valuation?.incomplete ?: 0
        if (unvalued > 0) block("partial") { Notice(R.drawable.ic_warning, text(R.string.invest_incomplete_count, "count" to unvalued)) }
        else if (account.balanceIncomplete) block("partial") { Notice(R.drawable.ic_warning, text(R.string.networth_incomplete, "count" to 1)) }
        if (valuation == null && loaded.past.size > 1) block("past") { PastBalance(loaded.past) }
        if (account.bankBalance != null) block("bank") { BankBalance(account, manage) }
        val allocation = Allocation(valuation?.positions.orEmpty())
        if (valuation != null) block("charts") { HoldingsCharts(allocation, accountId = id) }
        if (valuation != null) block("positions") {
            Column {
                SectionTitle(text(R.string.m_portfolio_securities))
                Rows(valuation.positions) { position ->
                    SecurityRow(position.security, position.referenceValue ?: position.value, position.simpleReturn, allocation.hue(position.security)) { navigator.open(Route.Holding(position.security.id, accountId = id)) }
                }
            }
        }
        if (operations.isNotEmpty()) block("operations") {
            Column {
                SectionTitle(text(R.string.m_holding_operations), action = if (!all && operations.size > 5) text(R.string.m_account_all) else null) { all = true }
                Rows(if (all) operations else operations.take(5)) { operation -> OperationRow(operation, named = true) { navigator.open(Route.NewOperation(id, operationId = operation.id)) } }
            }
        }
        if (invested && account.archived && operations.isNotEmpty()) block("archived") { Footnote(text(R.string.invest_op_archived)) }
        if (lines.isNotEmpty()) block("lines") {
            Column {
                SectionTitle(text(R.string.nav_transactions), action = text(R.string.m_account_all)) { navigator.open(Route.Lines(account.name, Filters(accountId = id))) }
                Rows(lines) { line ->
                    TransactionRow(line, about = "${shortDate(LocalDate.parse(line.date))} · ${book.category(line.categoryId)?.name ?: text(if (line.transferId != null) R.string.tx_transfer else R.string.tx_noCategory)}", onAccount = true, note = null) { navigator.open(Route.TransactionDetail(line.id)) }
                }
            }
        }
        if (lines.isEmpty() && operations.isEmpty() && valuation == null) block("empty") { Footnote(text(if (invested) R.string.m_account_noOperation else R.string.tx_empty)) }
        loaded.projection?.let { block("projection") { Projection(it) } }
        block("owner") {
            GroupCard {
                if (manage && !account.archived && !invested && account.bankBalance == null) {
                    ListRow(text(R.string.m_account_read), chevron = true, onClick = { showing = Showing.READ })
                    RowDivider()
                }
                ListRow(text(R.string.m_account_owner), label = true) {
                    Text(owners(account), textAlign = if (largeText) TextAlign.Start else TextAlign.End, style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                RowDivider()
                ListRow(text(R.string.history_title), chevron = true, onClick = { showing = Showing.HISTORY })
            }
        }
    }
    val close = { showing = null }
    when (showing) {
        Showing.READ -> if (shown != null) ReadBalance(shown, close)
        Showing.HISTORY -> HistorySheet("account/$id", close) { it.ledger.getAccountHistory(id) }
        null -> {}
    }
}

/** Every Member for a joint Account. */
@Composable
private fun owners(account: Account): String {
    val names = book.members[account.householdId].orEmpty().map { it.displayName }
    return if (account.householdId == null || names.isEmpty()) text(R.string.balances_you) else ListFormatter.getInstance(locale()).format(names)
}

/** What an investment Account gained, and what its figures leave out. */
@Composable
private fun ValuationNotes(valuation: Valuation) {
    Gain(valuation.gain, valuation.simpleReturn)
    val synced = valuation.positionsSyncedAt
    if (valuation.positionsSource == Valuation.PositionsSource.CONNECTOR && synced != null && synced < OffsetDateTime.now().minusDays(7)) {
        Text(text(R.string.invest_stale_note), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.error)
    }
    if (valuation.positions.any { it.costUnknown == true }) Text(text(R.string.invest_costPartial_note), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
}
