package com.brebond.budgestify.ui.settings

import androidx.browser.customtabs.CustomTabsIntent
import androidx.compose.foundation.layout.Arrangement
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
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.KeyboardCapitalization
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
import com.brebond.budgestify.session.ApiException
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.budget.Chosen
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
import java.io.IOException

/** A bank account nobody has said where to put yet. */
private val BankConnectionAccount.waiting get() = accountId == null && !ignored
/** As the server names a new Account after it. */
private val BankConnectionAccount.title get() = listOfNotNull(name, mask?.let { "··$it" }).joinToString(" ")

private val BankConnection.needsLogin get() = status == BankConnectionStatus.LOGIN_REQUIRED || attention == BankConnection.Attention.LOGIN_REQUIRED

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
    var placing by rememberSaveable { mutableStateOf<Pair<String, String>?>(null) }
    var removing by rememberSaveable { mutableStateOf<String?>(null) }
    var testing by rememberSaveable { mutableStateOf(false) }
    var away by rememberSaveable { mutableStateOf(false) }
    val data = load("banks") { it.connections.listConnections() }
    LifecycleResumeEffect(Unit) {
        if (away) { away = false; graph.changed() }
        onPauseOrDispose {}
    }
    val openWeb = { page: String -> away = true; CustomTabsIntent.Builder().build().launchUrl(context, "$server/settings/connections$page".toUri()) }
    val connect = {
        var connector: LinkToken.Connector? = null
        act(then = { if (connector == LinkToken.Connector.FAKE) testing = true else openWeb("") }) { connector = it.connections.createLinkToken().connector }
    }
    val sync = { bank: BankConnection -> act(R.string.m_bank_synced) { it.connections.syncConnection(bank.id) } }
    val pull = {
        // A bank that waits for its User is not asked, and one that fails does not stop the others.
        val ready = data.state.value.orEmpty().filter { !it.needsLogin && it.attention != BankConnection.Attention.TO_MAP }
        if (ready.isNotEmpty()) act(R.string.m_bank_synced) { api ->
            var failure: ApiException? = null
            for (bank in ready) try {
                api.connections.syncConnection(bank.id)
            } catch (e: ApiException) {
                failure = e
            }
            failure?.let { throw it }
        }
    }
    LoadedPage(text(R.string.m_bank_title), data, actions = { ActionIcon(R.drawable.ic_add, text(R.string.bank_connect), connect) }, onPull = pull) { banks ->
        if (banks.isEmpty()) {
            block("none") { Message(R.drawable.ic_account_balance, Hue.GREEN, text(R.string.bank_empty_title), text(R.string.m_bank_none), text(R.string.bank_connect), connect) }
            return@LoadedPage
        }
        for (bank in banks.sortedBy { it.attention == null }) block(bank.id) {
            GroupCard {
                val broken = bank.status != BankConnectionStatus.OK || bank.attention != null
                val last = bank.lastSyncAt?.let { agoInside(it) }
                val state = when {
                    bank.needsLogin -> text(R.string.m_bank_relogin)
                    bank.attention == BankConnection.Attention.TO_MAP -> text(R.string.m_bank_needsMap)
                    bank.attention == BankConnection.Attention.STALE -> last?.let { text(R.string.m_bank_stale, "when" to it) } ?: text(R.string.bank_neverSynced)
                    broken -> text(R.string.bank_failed)
                    bank.resyncing == true -> text(R.string.bank_refresh_inProgress)
                    else -> last?.let { text(R.string.m_bank_upToDate, "when" to it) } ?: text(R.string.bank_neverSynced)
                }
                ListRow(
                    bank.institutionName, subtitle = state, subtitleColor = if (broken) MaterialTheme.colorScheme.error else LocalPalette.current.income, chevron = true, onClick = { managing = bank.id },
                    leading = { MenuTile(if (broken) R.drawable.ic_link_off else R.drawable.ic_account_balance, if (broken) Hue.RED else Hue.GREEN) },
                )
                if (bank.needsLogin) MainButton(text(R.string.m_bank_reconnect), { openWeb("/${bank.id}") }, Modifier.padding(start = 16.dp, end = 16.dp, bottom = 16.dp))
                val known = bank.accounts.filterNot { it.waiting }.mapNotNull { book.account(it.accountId ?: it.sharedAccountId) }
                known.forEachIndexed { index, account ->
                    RowDivider(if (index == 0) 0.dp else 16.dp)
                    ListRow(account.name) { Amount(account.balance) }
                }
                for (account in bank.accounts.filter { it.waiting }) {
                    RowDivider()
                    ListRow(account.name, subtitle = text(R.string.m_bank_whereTo), subtitleColor = MaterialTheme.colorScheme.primary, chevron = true, onClick = { placing = bank.id to account.externalId })
                }
                if (bank.skipped > 0) Footnote(text(R.string.bank_skipped, "count" to bank.skipped), Modifier.padding(horizontal = 8.dp))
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
                if (bank.resyncing != true && bank.attention != BankConnection.Attention.TO_MAP) {
                    RowDivider()
                    ListRow(text(R.string.bank_refresh), subtitle = text(R.string.m_bank_refreshHint), onClick = { managing = null; act(R.string.bank_refresh_started) { it.connections.refreshConnection(bank.id) } })
                }
                RowDivider()
                ListRow(text(R.string.m_settings_web), onClick = { managing = null; openWeb("/${bank.id}") })
                RowDivider()
                ListRow(text(R.string.bank_remove), titleColor = MaterialTheme.colorScheme.error, onClick = { managing = null; removing = bank.id })
            }
            GroupTitle(text(R.string.bank_map_title))
            Rows(bank.accounts, inset = 16.dp) { account ->
                val place = book.account(account.accountId ?: account.sharedAccountId)?.name ?: text(if (account.ignored) R.string.m_bank_ignored else R.string.m_bank_whereTo)
                ListRow(account.title, subtitle = place, chevron = true, onClick = { managing = null; placing = bank.id to account.externalId })
            }
            for (account in bank.accounts) FedElsewhere(account)
        }
    }
    placing?.let { (bankId, externalId) ->
        val account = banks.firstOrNull { it.id == bankId }?.accounts?.firstOrNull { it.externalId == externalId } ?: return@let
        // An Account receives the lines of one bank account only.
        val fed = banks.flatMap { it.accounts }.filter { it !== account }.mapNotNull { it.accountId }.toSet()
        PlaceSheet(account, fed, { placing = null }) { mapping ->
            act(R.string.bank_map_saved) {
                val bank = it.connections.mapConnectionAccounts(bankId, MapAccountsRequest(listOf(mapping)))
                try {
                    // The server refuses to read a bank while one of its accounts has no place.
                    if (bank.accounts.none { account -> account.waiting }) it.connections.syncConnection(bankId)
                } catch (_: IOException) {
                    // The place is kept whatever comes of it: the list says when a bank could not be read.
                }
            }
        }
    }
    banks.firstOrNull { it.id == removing }?.let { bank -> Confirm(bank.institutionName, text(R.string.bank_confirmRemove), text(R.string.bank_remove), { removing = null }) { act(R.string.bank_removed) { it.connections.deleteConnection(bank.id) } } }
    if (testing) TextDialog(text(R.string.bank_dev_title), "fake-1", { testing = false }, R.string.m_bank_connected, words = false, empty = false) { api, token -> api.connections.createConnection(CreateConnectionRequest(token)) }
}

/** Another Member's bank already feeds a joint Account from this same bank account. */
@Composable
private fun FedElsewhere(account: BankConnectionAccount) {
    val joint = book.account(account.sharedAccountId) ?: return
    Footnote(text(if (account.ignored) R.string.bank_map_shared else R.string.bank_map_sharedTwice, "name" to joint.name))
}

/** Which Account a bank account feeds: a new one, of the User or joint, one that exists and is not [fed] already, or none. */
@Composable
private fun PlaceSheet(account: BankConnectionAccount, fed: Set<String>, onClose: () -> Unit, onPick: (AccountMapping) -> Unit) = ChoiceSheet(account.title, onClose) {
    var name by rememberSaveable { mutableStateOf(account.title.take(100)) }
    val new = { householdId: String? -> AccountMapping(account.externalId, newAccount = AccountMappingNewAccount(householdId, name.trim().ifEmpty { account.title.take(100) })) }
    FedElsewhere(account)
    val pick = { mapping: AccountMapping -> onClose(); onPick(mapping) }
    if (account.currency == null) Footnote(text(R.string.bank_map_noCurrency))
    else {
        OutlinedTextField(name, { name = it.take(100) }, Modifier.fillMaxWidth(), label = { Text(text(R.string.bank_map_newName)) }, singleLine = true, shape = RoundedCornerShape(16.dp), keyboardOptions = KeyboardOptions(KeyboardCapitalization.Sentences))
        GroupCard {
            ListRow(text(R.string.bank_map_new), subtitle = text(R.string.balances_you), onClick = { pick(new(null)) })
            for (home in book.homes.filter { book.canManage(it.id) }) {
                RowDivider()
                ListRow(text(R.string.bank_map_new), subtitle = "${text(R.string.accounts_joint)} · ${home.name}", onClick = { pick(new(home.id)) })
            }
        }
        val same = book.openAccounts.filter { it.currency == account.currency && it.id !in fed && book.canManage(it.householdId) }
        if (same.isNotEmpty()) {
            GroupTitle(text(R.string.m_bank_existing))
            Rows(same, inset = 64.dp) { known -> ListRow(known.name, leading = { AccountTile(known) }, onClick = { pick(AccountMapping(account.externalId, accountId = known.id)) }) { if (known.id == account.accountId) Chosen(true) else Amount(known.balance) } }
        }
    }
    GroupCard { ListRow(text(R.string.bank_map_ignore), onClick = { pick(AccountMapping(account.externalId, ignore = true)) }) }
}
