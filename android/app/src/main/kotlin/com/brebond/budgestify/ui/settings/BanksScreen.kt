package com.brebond.budgestify.ui.settings

import androidx.browser.customtabs.CustomTabsIntent
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri
import androidx.lifecycle.compose.LifecycleResumeEffect
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.AccountMapping
import com.brebond.budgestify.api.models.AccountMappingNewAccount
import com.brebond.budgestify.api.models.BankConnection
import com.brebond.budgestify.api.models.BankConnectionAccount
import com.brebond.budgestify.api.models.BankConnectionStatus
import com.brebond.budgestify.api.models.CreateConnectionRequest
import com.brebond.budgestify.api.models.LinkToken
import com.brebond.budgestify.api.models.MapAccountsRequest
import com.brebond.budgestify.app.graph
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.canManage
import com.brebond.budgestify.ui.components.AccountTile
import com.brebond.budgestify.ui.components.ActionIcon
import com.brebond.budgestify.ui.components.Amount
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.Confirm
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.GroupTitle
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.MainButton
import com.brebond.budgestify.ui.components.MenuTile
import com.brebond.budgestify.ui.components.Message
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.TextDialog
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import com.brebond.budgestify.ui.theme.LocalPalette
import com.brebond.budgestify.ui.wealth.agoInside

/** A bank account nobody has said where to put yet. */
private val BankConnectionAccount.waiting get() = accountId == null && sharedAccountId == null && !ignored

/**
 * The banks the server reads. The bank's own login opens on the server's web page, in the browser: Plaid's Android
 * library is proprietary, and a login never passes through this app.
 */
@Composable
fun BanksScreen() {
    val act = rememberAct()
    val context = LocalContext.current
    val graph = graph()
    val server = graph.signedIn?.serverUrl.orEmpty()
    var managing by rememberSaveable { mutableStateOf<String?>(null) }
    var placing by remember { mutableStateOf<Pair<String, BankConnectionAccount>?>(null) }
    var removing by remember { mutableStateOf<BankConnection?>(null) }
    var testing by rememberSaveable { mutableStateOf(false) }
    var away by rememberSaveable { mutableStateOf(false) }
    val data = load("banks") { it.connections.listConnections() }
    LifecycleResumeEffect(Unit) {
        if (away) { away = false; graph.changed() }
        onPauseOrDispose {}
    }
    val openWeb = { away = true; CustomTabsIntent.Builder().build().launchUrl(context, "$server/settings/connections".toUri()) }
    val connect = {
        var connector: LinkToken.Connector? = null
        act(then = { if (connector == LinkToken.Connector.FAKE) testing = true else openWeb() }) { connector = it.connections.createLinkToken().connector }
    }
    val sync = { bank: BankConnection -> act(R.string.m_bank_synced) { it.connections.syncConnection(bank.id) } }
    val pull = {
        val ready = data.state.value.orEmpty().filter { bank -> bank.status == BankConnectionStatus.OK && bank.accounts.none { it.waiting } }
        if (ready.isNotEmpty()) act(R.string.m_bank_synced) { api -> for (bank in ready) api.connections.syncConnection(bank.id) }
    }
    LoadedPage(text(R.string.m_bank_title), data, actions = { ActionIcon(R.drawable.ic_add, text(R.string.bank_connect), connect) }, onPull = pull) { banks ->
        if (banks.isEmpty()) {
            block("none") { Message(R.drawable.ic_account_balance, Hue.GREEN, text(R.string.bank_empty_title), text(R.string.m_bank_none), text(R.string.bank_connect), connect) }
            return@LoadedPage
        }
        for (bank in banks.sortedBy { it.attention == null }) block(bank.id) {
            GroupCard {
                val broken = bank.status != BankConnectionStatus.OK || bank.attention == BankConnection.Attention.LOGIN_REQUIRED || bank.attention == BankConnection.Attention.STALE
                val state = when {
                    bank.status == BankConnectionStatus.LOGIN_REQUIRED || bank.attention == BankConnection.Attention.LOGIN_REQUIRED -> text(R.string.m_bank_relogin)
                    broken -> text(R.string.bank_failed)
                    bank.resyncing == true -> text(R.string.bank_refresh_inProgress)
                    else -> bank.lastSyncAt?.let { text(R.string.m_bank_upToDate, "when" to agoInside(it)) } ?: text(R.string.bank_neverSynced)
                }
                ListRow(
                    bank.institutionName, subtitle = state, subtitleColor = if (broken) MaterialTheme.colorScheme.error else LocalPalette.current.income, chevron = true, onClick = { managing = bank.id },
                    leading = { MenuTile(if (broken) R.drawable.ic_link_off else R.drawable.ic_account_balance, if (broken) Hue.RED else Hue.GREEN) },
                )
                if (broken) MainButton(text(R.string.m_bank_reconnect), openWeb, Modifier.padding(start = 16.dp, end = 16.dp, bottom = 16.dp))
                val known = bank.accounts.mapNotNull { book.account(it.accountId ?: it.sharedAccountId) }
                known.forEachIndexed { index, account ->
                    RowDivider(if (index == 0) 0.dp else 16.dp)
                    ListRow(account.name) { Amount(account.balance) }
                }
                for (account in bank.accounts.filter { it.waiting }) {
                    RowDivider()
                    ListRow(account.name, subtitle = text(R.string.m_bank_whereTo), subtitleColor = MaterialTheme.colorScheme.primary, chevron = true, onClick = { placing = bank.id to account })
                }
            }
        }
        block("connect") {
            Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
                Footnote(text(R.string.m_bank_reads))
                MainButton(text(R.string.bank_connect), connect, enabled = !act.busy)
            }
        }
    }
    val banks = data.state.value ?: return
    banks.firstOrNull { it.id == managing }?.let { bank ->
        ChoiceSheet(bank.institutionName, { managing = null }) {
            GroupCard {
                ListRow(text(R.string.bank_sync), onClick = { managing = null; sync(bank) })
                RowDivider()
                ListRow(text(R.string.bank_refresh), subtitle = text(R.string.m_bank_refreshHint), onClick = { managing = null; act(R.string.bank_refresh_started) { it.connections.refreshConnection(bank.id) } })
                RowDivider()
                ListRow(text(R.string.bank_remove), titleColor = MaterialTheme.colorScheme.error, onClick = { managing = null; removing = bank })
            }
            GroupTitle(text(R.string.bank_map_title))
            Rows(bank.accounts, inset = 16.dp) { account ->
                val place = book.account(account.accountId ?: account.sharedAccountId)?.name ?: text(if (account.ignored) R.string.m_bank_ignored else R.string.m_bank_whereTo)
                ListRow(listOfNotNull(account.name, account.mask?.let { "··$it" }).joinToString(" "), subtitle = place, chevron = account.sharedAccountId == null, onClick = if (account.sharedAccountId != null) null else ({ managing = null; placing = bank.id to account }))
            }
        }
    }
    placing?.let { (bankId, account) -> PlaceSheet(account, { placing = null }) { mapping -> 
        act(R.string.bank_map_saved) {
            val bank = it.connections.mapConnectionAccounts(bankId, MapAccountsRequest(listOf(mapping)))
            // The server refuses to read a bank while one of its accounts has no place.
            if (bank.accounts.none { account -> account.waiting }) it.connections.syncConnection(bankId)
        }
    } }
    removing?.let { bank -> Confirm(bank.institutionName, text(R.string.bank_confirmRemove), text(R.string.bank_remove), { removing = null }) { act(R.string.bank_removed) { it.connections.deleteConnection(bank.id) } } }
    if (testing) TextDialog(text(R.string.bank_dev_title), "fake-1", { testing = false }, words = false, empty = false) { token -> act(R.string.m_bank_connected) { it.connections.createConnection(CreateConnectionRequest(token)) } }
}

/** Which Account a bank account feeds: a new one, of the User or joint, one that exists, or none. */
@Composable
private fun PlaceSheet(account: BankConnectionAccount, onClose: () -> Unit, onPick: (AccountMapping) -> Unit) = ChoiceSheet(account.name, onClose) {
    val pick = { mapping: AccountMapping -> onClose(); onPick(mapping) }
    if (account.currency == null) Footnote(text(R.string.bank_map_noCurrency))
    else {
        GroupCard {
            ListRow(text(R.string.bank_map_new), subtitle = text(R.string.balances_you), onClick = { pick(AccountMapping(account.externalId, newAccount = AccountMappingNewAccount(name = account.name))) })
            for (home in book.homes.filter { book.canManage(it.id) }) {
                RowDivider()
                ListRow(text(R.string.bank_map_new), subtitle = "${text(R.string.accounts_joint)} · ${home.name}", onClick = { pick(AccountMapping(account.externalId, newAccount = AccountMappingNewAccount(home.id, account.name))) })
            }
        }
        val same = book.openAccounts.filter { it.currency == account.currency && it.bankBalance == null }
        if (same.isNotEmpty()) {
            GroupTitle(text(R.string.m_bank_existing))
            Rows(same, inset = 64.dp) { known -> ListRow(known.name, leading = { AccountTile(known) }, onClick = { pick(AccountMapping(account.externalId, accountId = known.id)) }) { Amount(known.balance) } }
        }
    }
    GroupCard { ListRow(text(R.string.bank_map_ignore), onClick = { pick(AccountMapping(account.externalId, ignore = true)) }) }
}
