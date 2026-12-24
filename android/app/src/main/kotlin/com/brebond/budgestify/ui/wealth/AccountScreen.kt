package com.brebond.budgestify.ui.wealth

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.Account
import com.brebond.budgestify.api.models.GetAccountProjection200Response
import com.brebond.budgestify.api.models.Transaction
import com.brebond.budgestify.session.ApiException
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.LineChart
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.SectionTitle
import com.brebond.budgestify.ui.components.TransactionRow
import com.brebond.budgestify.ui.components.Value
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import java.time.LocalDate

private class AccountData(val account: Account, val lines: List<Transaction>, val projection: GetAccountProjection200Response?)

@Composable
fun AccountScreen(id: String) {
    val navigator = LocalNavigator.current
    val data = load("account/$id") { api ->
        coroutineScope {
            val account = async { api.ledger.getAccount(id) }
            val lines = async { api.ledger.listTransactions(accountId = id, limit = 5).transactions }
            val projection = async {
                try {
                    api.ledger.getAccountProjection(id)
                } catch (_: ApiException) {
                    null // not for this kind of Account
                }
            }
            AccountData(account.await(), lines.await(), projection.await())
        }
    }
    LoadedPage(data.state.value?.account?.name ?: text(R.string.tx_field_account), data) { (account, lines, projection) ->
        block("balance") {
            Column(Modifier.padding(horizontal = 4.dp)) {
                Text("${text(R.string.accounts_balance)} · ${account.currency}", color = MaterialTheme.colorScheme.onSurfaceVariant)
                Text(account.balance.text(), style = MaterialTheme.typography.displaySmall)
                Text(accountState(account), color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        if (projection != null && projection.points.size > 1) block("projection") {
            GroupCard {
                val last = projection.points.last().balance.text()
                LineChart(projection.points.map { it.balance.minor }, Hue.BLUE.colors.solid, text(R.string.m_account_projection, "amount" to last))
                Footnote(text(R.string.m_account_projection, "amount" to last), Modifier.padding(8.dp))
            }
        }
        if (lines.isNotEmpty()) block("lines") {
            Column {
                SectionTitle(text(R.string.nav_transactions))
                Rows(lines) { line ->
                    TransactionRow(line, about = "${shortDate(LocalDate.parse(line.date))} · ${book.category(line.categoryId)?.name ?: text(if (line.transferId != null) R.string.tx_transfer else R.string.tx_noCategory)}", onAccount = true, note = null) { navigator.open(Route.TransactionDetail(line.id)) }
                }
            }
        }
        block("owner") {
            GroupCard { ListRow(text(R.string.m_account_owner)) { Value(book.household(account.householdId)?.name ?: text(R.string.balances_you)) } }
        }
    }
}

private operator fun AccountData.component1() = account
private operator fun AccountData.component2() = lines
private operator fun AccountData.component3() = projection
