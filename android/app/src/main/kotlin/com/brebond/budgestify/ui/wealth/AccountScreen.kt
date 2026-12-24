package com.brebond.budgestify.ui.wealth

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.Account
import com.brebond.budgestify.api.models.AccountType
import com.brebond.budgestify.api.models.GetAccountProjection200Response
import com.brebond.budgestify.api.models.Operation
import com.brebond.budgestify.api.models.Transaction
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.session.ApiException
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.canManage
import com.brebond.budgestify.ui.components.ActionIcon
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.LineChart
import com.brebond.budgestify.ui.components.Point
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.MainButton
import com.brebond.budgestify.ui.components.Notice
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.SectionTitle
import com.brebond.budgestify.ui.components.TransactionRow
import com.brebond.budgestify.ui.components.Value
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.components.clickableRow
import com.brebond.budgestify.ui.decimalSeparator
import com.brebond.budgestify.ui.keeping
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import com.brebond.budgestify.ui.transactions.LoadMore
import com.brebond.budgestify.ui.transactions.paged
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import java.time.LocalDate

private class AccountData(val account: Account, val more: Boolean, val lines: List<Transaction>, val projection: GetAccountProjection200Response?, val operations: List<Operation>)

@Composable
fun AccountScreen(id: String) {
    val navigator = LocalNavigator.current
    var all by rememberSaveable { mutableStateOf(false) }
    var pages by rememberSaveable { mutableIntStateOf(1) }
    var reading by rememberSaveable { mutableStateOf(false) }
    val manage = LocalBook.current.state.value?.let { it.account(id) != null && it.canManage(it.account(id)?.householdId) } == true
    val data = load("account/$id/$all/$pages") { api ->
        coroutineScope {
            val account = async { api.ledger.getAccount(id) }
            val lines = async { paged(pages) { api.ledger.listTransactions(accountId = id, cursor = it, limit = if (all) 100 else 5) } }
            val projection = async {
                try {
                    api.ledger.getAccountProjection(id)
                } catch (_: ApiException) {
                    null // not for this kind of Account
                }
            }
            val operations = async { if (account.await().type == AccountType.INVESTMENT) api.portfolio.listOperations(id).asReversed() else emptyList() }
            AccountData(account.await(), all && lines.await().more, lines.await().lines, projection.await(), operations.await())
        }
    }.keeping()
    val invested = data.state.value?.account?.type == AccountType.INVESTMENT
    LoadedPage(data.state.value?.account?.name ?: text(R.string.tx_field_account), data, actions = {
        if (invested && data.state.value?.account?.archived == false) ActionIcon(R.drawable.ic_add, text(R.string.m_op_new)) { navigator.open(Route.NewOperation(id)) }
        if (manage) ActionIcon(R.drawable.ic_edit, text(R.string.accounts_edit)) { navigator.open(Route.EditAccount(id)) } }) { (account, lines, projection, operations) ->
        block("balance") {
            Column(Modifier.padding(horizontal = 4.dp)) {
                Text("${text(R.string.accounts_balance)} · ${account.currency}", color = MaterialTheme.colorScheme.onSurfaceVariant)
                Text(account.balance.text(), style = MaterialTheme.typography.displaySmall)
                Text(accountState(account), color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        val bank = account.bankBalance
        if (account.driftPersistent == true && bank != null) block("drift") {
            Notice(R.drawable.ic_warning, text(R.string.accounts_drift_title), text(R.string.m_account_drift, "amount" to bank.text()), modifier = Modifier.clickableRow(if (manage) ({ reading = true }) else null))
        }
        if (account.balanceIncomplete == true) block("partial") { Notice(R.drawable.ic_warning, text(R.string.networth_incomplete, "count" to 1)) }
        if (projection != null && projection.points.size > 1) block("projection") {
            GroupCard {
                val last = projection.points.last().balance.text()
                LineChart(projection.points.map { Point(LocalDate.parse(it.date), it.balance.minor, it.balance.text()) }, Hue.BLUE.colors.solid, text(R.string.m_account_projection, "amount" to last))
                Footnote(text(R.string.m_account_projection, "amount" to last), Modifier.padding(8.dp))
            }
        }
        if (lines.isNotEmpty()) block("lines") {
            Column {
                SectionTitle(text(R.string.nav_transactions), action = if (!all && lines.size == 5) text(R.string.m_account_all) else null) { all = true }
                Rows(lines) { line ->
                    TransactionRow(line, about = "${shortDate(LocalDate.parse(line.date))} · ${book.category(line.categoryId)?.name ?: text(if (line.transferId != null) R.string.tx_transfer else R.string.tx_noCategory)}", onAccount = true, note = null) { navigator.open(Route.TransactionDetail(line.id)) }
                }
            }
        }
        if (data.state.value?.more == true) block("more") { LoadMore { pages++ } }
        if (operations.isNotEmpty()) block("operations") {
            Column {
                SectionTitle(text(R.string.m_holding_operations), action = if (!all && operations.size > 5) text(R.string.m_account_all) else null) { all = true }
                Rows(if (all) operations else operations.take(5)) { operation -> OperationRow(operation, named = true) { navigator.open(Route.NewOperation(id, operationId = operation.id)) } }
            }
        }
        if (lines.isEmpty() && operations.isEmpty()) block("empty") { Footnote(text(if (invested) R.string.m_account_noOperation else R.string.tx_empty)) }
        if (invested && account.archived && operations.isNotEmpty()) block("archived") { Footnote(text(R.string.invest_op_archived)) }
        block("owner") {
            GroupCard {
                if (manage && !account.archived && account.type != AccountType.INVESTMENT) {
                    ListRow(text(R.string.m_account_read), chevron = true, onClick = { reading = true })
                    RowDivider()
                }
                ListRow(text(R.string.m_account_owner)) { Value(book.household(account.householdId)?.name ?: text(R.string.balances_you)) }
            }
        }
    }
    val account = data.state.value?.account
    if (reading && account != null) ReadBalance(account) { reading = false }
}

/** Sets the Account right with what the bank says: its own figure when it is connected, else the one typed. */
@Composable
private fun ReadBalance(account: Account, onClose: () -> Unit) {
    val act = rememberAct()
    val decimal = decimalSeparator(locale())
    var typed by rememberSaveable { mutableStateOf(account.balance.input(decimal)) }
    ChoiceSheet(text(R.string.m_account_read), onClose) {
        val bank = account.bankBalance
        if (bank != null) {
            GroupCard { ListRow(text(R.string.m_account_bankSays)) { Text(bank.text(), style = MaterialTheme.typography.titleMedium) } }
            Footnote(text(if (account.historyLoading == true) R.string.accounts_drift_loading else R.string.m_account_alignHow))
            MainButton(text(R.string.accounts_drift_align), { onClose(); act(R.string.accounts_drift_aligned) { it.ledger.alignAccountBalance(account.id) } }, enabled = account.historyLoading != true && account.alignOpeningBalance != null && !act.busy)
        } else {
            val balance = Money.parse(typed, account.currency, decimal)
            OutlinedTextField(typed, { typed = it }, Modifier.fillMaxWidth(), label = { Text(text(R.string.m_account_today)) }, singleLine = true, shape = RoundedCornerShape(16.dp), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Text))
            Footnote(text(R.string.m_account_readHow))
            MainButton(text(R.string.common_save), {
                onClose()
                act(R.string.accounts_saved) { it.ledger.updateAccount(account.id, account.input().copy(openingBalance = account.openingBalance + (balance!! - account.balance))) }
            }, enabled = balance != null && balance != account.balance && !act.busy)
        }
    }
}

private operator fun AccountData.component1() = account
private operator fun AccountData.component2() = lines
private operator fun AccountData.component3() = projection
private operator fun AccountData.component4() = operations
