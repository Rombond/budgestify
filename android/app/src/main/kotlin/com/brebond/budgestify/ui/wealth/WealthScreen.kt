package com.brebond.budgestify.ui.wealth

import com.brebond.budgestify.ui.dayNow
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.Account
import com.brebond.budgestify.api.models.AccountType
import com.brebond.budgestify.api.models.NetWorth
import com.brebond.budgestify.session.ApiException
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.components.AccountTile
import com.brebond.budgestify.ui.components.ActionIcon
import com.brebond.budgestify.ui.components.Amount
import com.brebond.budgestify.ui.components.Choice
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.LineChart
import com.brebond.budgestify.ui.components.Point
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.MenuRow
import com.brebond.budgestify.ui.components.Notice
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.SectionTitle
import com.brebond.budgestify.ui.components.SwitchRow
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.day
import com.brebond.budgestify.ui.home.AccountButton
import com.brebond.budgestify.ui.home.NoAccount
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import com.brebond.budgestify.ui.theme.LocalPalette
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import java.time.LocalDate
import java.time.OffsetDateTime
import java.time.YearMonth
import java.time.temporal.ChronoUnit

private enum class Period(val months: Long?, val label: Int) {
    QUARTER(3, R.string.networth_period_3m), HALF(6, R.string.m_wealth_6m), YEAR(12, R.string.m_wealth_1y), ALL(null, R.string.networth_period_all)
}

private class WealthData(val now: NetWorth, val lastMonth: NetWorth?, val securities: Map<String, Int>)

@Composable
fun WealthScreen() {
    val navigator = LocalNavigator.current
    val accounts = LocalBook.current.state.value?.accounts.orEmpty()
    var all by rememberSaveable { mutableStateOf(false) }
    var period by rememberSaveable { mutableStateOf(Period.YEAR) }
    val joint = accounts.mapNotNull { it.householdId }.toSet()
    val sharing = LocalBook.current.state.value?.households.orEmpty().filter { it.id in joint }.sortedBy { it.kind }
    // The server never adds the User's own Accounts to the joint ones: each has its total.
    var householdId by rememberSaveable { mutableStateOf<String?>(null) }
    // The last joint Account may be gone, and its Household with it.
    val scope = householdId.takeIf { id -> sharing.any { it.id == id } }
    // The amounts of one are never shown for the other while they are read.
    val data = key(scope) {
        load("wealth/$scope") { api ->
            coroutineScope {
                val today = dayNow()
                val now = async { api.portfolio.getNetWorth(householdId = scope) }
                val lastMonth = async { api.portfolio.getNetWorth(householdId = scope, date = YearMonth.from(today).atDay(1).minusDays(1).toString()) }
                val portfolio = async {
                    try {
                        api.portfolio.getPortfolio().accounts.associate { it.accountId to it.positions.size }
                    } catch (_: ApiException) {
                        emptyMap()
                    }
                }
                WealthData(now.await(), lastMonth.await(), portfolio.await())
            }
        }
    }
    val history = key(scope) {
        load("wealth-history/$period/$scope") { api ->
            api.portfolio.getNetWorthHistory(householdId = scope, from = period.months?.let { dayNow().minusMonths(it).toString() }, all = true.takeIf { period.months == null })
        }
    }
    LoadedPage(text(R.string.nav_group_wealth), data, root = true, actions = {
        ActionIcon(R.drawable.ic_add, text(R.string.accounts_new)) { navigator.open(Route.EditAccount()) }
        AccountButton()
    }, choices = {
        if (sharing.isNotEmpty()) block("scope") { Choice(listOf(null to text(R.string.balances_you)) + sharing.map { it.id to it.name }, scope) { householdId = it } }
    }) { wealth ->
        if (accounts.isEmpty()) block("none") { NoAccount() }
        else {
            block("total") {
                Column(Modifier.padding(horizontal = 4.dp)) {
                    Text("${text(R.string.networth_title)} · ${wealth.now.currency}", color = MaterialTheme.colorScheme.onSurfaceVariant)
                    Text(wealth.now.total.text(), style = MaterialTheme.typography.displaySmall)
                    wealth.lastMonth?.takeIf { it.currency == wealth.now.currency }?.let {
                        val change = wealth.now.total - it.total
                        Text(text(R.string.m_wealth_thisMonth, "amount" to change.text(plus = true)), color = if (change.isNegative) MaterialTheme.colorScheme.error else LocalPalette.current.income)
                    }
                }
            }
            val partial = wealth.now.incompleteAccountIds.size
            if (partial > 0) block("partial") { Notice(R.drawable.ic_warning, text(R.string.networth_incomplete, "count" to partial)) }
            block("history") {
                GroupCard {
                    key(scope) {
                        Curve(history, R.string.m_wealth_few) { days ->
                            LineChart(days.map { Point(LocalDate.parse(it.date), it.total.minor, it.total.text()) }, MaterialTheme.colorScheme.primary, text(R.string.m_wealth_chart, "from" to days.first().total.text(), "to" to days.last().total.text()))
                        }
                    }
                    Choice(Period.entries.map { it to text(it.label) }, period, Modifier.padding(16.dp)) { period = it }
                }
            }
            val shown = accounts.filter { all || !it.archived && !it.hidden }
            val (investments, others) = shown.partition { it.type == AccountType.INVESTMENT }
            if (others.isNotEmpty()) block("accounts") {
                Column {
                    SectionTitle(text(R.string.nav_accounts))
                    Rows(others, inset = 64.dp) { AccountRow(it) }
                }
            }
            if (investments.isNotEmpty()) block("investments") {
                Rows(investments, inset = 64.dp) { account -> AccountRow(account, wealth.securities[account.id]?.let { text(R.string.m_wealth_securities, "count" to it) }) }
            }
            // Without this an archived Account could never be brought back.
            if (accounts.any { it.archived || it.hidden }) block("all") { GroupCard { SwitchRow(text(R.string.m_wealth_showAll), all) { all = it } } }
        }
        block("placements") {
            Column {
                SectionTitle(text(R.string.m_wealth_placements))
                GroupCard {
                    // With a single investment Account, its own page already shows the same Securities.
                    if (accounts.count { it.type == AccountType.INVESTMENT && !it.archived } != 1) {
                        MenuRow(R.drawable.ic_work, Hue.BLUE, text(R.string.m_wealth_portfolio), Route.Portfolio)
                        RowDivider(64.dp)
                    }
                    MenuRow(R.drawable.ic_speed, Hue.TEAL, text(R.string.room_title), Route.ContributionRoom)
                }
            }
        }
    }
}

@Composable
private fun AccountRow(account: Account, about: String? = null) {
    val navigator = LocalNavigator.current
    // Put away, how fresh it is no longer matters.
    val away = account.archived || account.hidden
    val alert = if (away) null else silentSince(account) ?: text(R.string.accounts_drift_badge).takeIf { account.driftPersistent == true }
    val state = when {
        about == null || away -> accountState(account)
        account.householdId != null -> "${accountState(account)} · $about"
        else -> about
    }
    ListRow(
        account.name, leading = { AccountTile(account) }, chevron = true, subtitle = alert ?: state,
        subtitleColor = if (alert != null) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
        selected = navigator.shows(Route.AccountDetail(account.id)), onClick = { navigator.open(Route.AccountDetail(account.id)) },
    ) { Amount(account.balance, note = text(R.string.invest_incomplete).takeIf { account.balanceIncomplete }, noteColor = MaterialTheme.colorScheme.error) }
}

/** Said when the bank that feeds the Account went silent for two days: its balance may be old. */
@Composable
fun silentSince(account: Account): String? =
    account.bankUpdatedAt?.takeIf { it < OffsetDateTime.now().minusDays(2) }?.let { text(R.string.accounts_stale, "date" to shortDate(it.day())) }

/** Whose it is when it is joint, else how fresh the bank's figures are, else what kind of Account it is. */
@Composable
fun accountState(account: Account): String {
    val household = book.household(account.householdId)
    val updated = account.bankUpdatedAt
    return when {
        account.archived -> text(R.string.accounts_archived)
        account.hidden -> text(R.string.m_wealth_hidden)
        household != null -> "${text(R.string.accounts_joint)} · ${household.name}"
        updated != null -> text(R.string.m_account_updated, "when" to agoInside(updated))
        else -> accountType(account.type)
    }
}

/** "il y a 3 h", inside a sentence. */
@Composable
fun agoInside(time: OffsetDateTime): String {
    val minutes = ChronoUnit.MINUTES.between(time, OffsetDateTime.now()).coerceAtLeast(1)
    return when {
        minutes < 60 -> text(R.string.m_ago_minutes, "count" to minutes)
        minutes < 60 * 24 -> text(R.string.m_ago_hours, "count" to minutes / 60)
        else -> text(R.string.m_ago_days, "count" to minutes / (60 * 24))
    }
}

@Composable
fun accountType(type: AccountType): String = text(
    when (type) {
        AccountType.CHECKING -> R.string.accounts_type_checking
        AccountType.SAVINGS -> R.string.accounts_type_savings
        AccountType.CREDIT_CARD -> R.string.accounts_type_credit_card
        AccountType.LOAN -> R.string.accounts_type_loan
        AccountType.LINE_OF_CREDIT -> R.string.accounts_type_line_of_credit
        AccountType.INVESTMENT -> R.string.accounts_type_investment
        AccountType.CASH -> R.string.accounts_type_cash
        else -> R.string.accounts_type_other
    },
)
