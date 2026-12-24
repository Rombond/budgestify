package com.brebond.budgestify.ui.home

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.Account
import com.brebond.budgestify.api.models.AccountType
import com.brebond.budgestify.api.models.BankConnection
import com.brebond.budgestify.api.models.ProjectionPoint
import com.brebond.budgestify.session.Api
import com.brebond.budgestify.ui.components.Notice
import com.brebond.budgestify.ui.components.clickableRow
import com.brebond.budgestify.ui.day
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import java.time.LocalDate

private class Warnings(val short: List<Pair<Account, ProjectionPoint>>, val banks: List<BankConnection>)

private suspend fun readWarnings(api: Api): Warnings = coroutineScope {
    val banks = async { quietly { api.connections.listConnections() }.orEmpty().filter { it.attention != null } }
    val held = quietly { api.ledger.listAccounts() }.orEmpty()
        .filter { (it.type == AccountType.CHECKING || it.type == AccountType.SAVINGS) && !it.hidden && !it.archived && !it.balance.isNegative }
    val lowest = held.map { account -> async { quietly { api.ledger.getAccountProjection(account.id) }?.lowest?.let { account to it } } }.awaitAll()
    Warnings(lowest.filterNotNull().filter { it.second.balance.isNegative }.sortedBy { it.second.date }, banks.await())
}

/** Home is complete without a warning: what could not be read is left out. */
private suspend fun <T> quietly(read: suspend () -> T): T? = try {
    read()
} catch (e: CancellationException) {
    throw e
} catch (_: Exception) {
    null
}

/**
 * What needs someone before the figures can be trusted: an Account about to go below zero, a bank that stopped. Read on its
 * own once Home is there, which never waits for it.
 */
@Composable
fun HomeWarnings() {
    val navigator = LocalNavigator.current
    val warnings = load("home-warnings", ::readWarnings).state.value ?: return
    Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
        for ((account, low) in warnings.short) Notice(
            R.drawable.ic_warning, text(R.string.projection_short, "account" to account.name, "amount" to low.balance.text(), "date" to shortDate(LocalDate.parse(low.date))),
            hue = Hue.RED, modifier = Modifier.clickableRow { navigator.open(Route.AccountDetail(account.id)) },
        )
        for (bank in warnings.banks) Notice(
            R.drawable.ic_link_off,
            text(
                when (bank.attention) {
                    BankConnection.Attention.LOGIN_REQUIRED -> R.string.home_bank_login_required
                    BankConnection.Attention.TO_MAP -> R.string.home_bank_to_map
                    else -> R.string.home_bank_stale
                },
                "bank" to bank.institutionName,
            ),
            bank.lastSyncAt?.let { text(R.string.home_bank_since, "date" to shortDate(it.day())) },
            modifier = Modifier.clickableRow { navigator.open(Route.Banks) },
        )
        if (warnings.short.isNotEmpty() || warnings.banks.isNotEmpty()) Spacer(Modifier)
    }
}
