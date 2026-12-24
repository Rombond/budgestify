package com.brebond.budgestify.ui.wealth

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.AccountType
import com.brebond.budgestify.api.models.HoldingDetail
import com.brebond.budgestify.api.models.Operation
import com.brebond.budgestify.api.models.OperationKind
import com.brebond.budgestify.api.models.Portfolio
import com.brebond.budgestify.api.models.PositionValue
import com.brebond.budgestify.api.models.Security
import com.brebond.budgestify.api.models.SecurityKind
import com.brebond.budgestify.api.models.SecurityPrice
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.session.Api
import com.brebond.budgestify.session.ApiException
import com.brebond.budgestify.ui.HIDDEN_AMOUNT
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.LocalHideAmounts
import com.brebond.budgestify.ui.components.ActionIcon
import com.brebond.budgestify.ui.components.Amount
import com.brebond.budgestify.ui.components.Avatar
import com.brebond.budgestify.ui.components.Choice
import com.brebond.budgestify.ui.components.Confirm
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.LineChart
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.MenuTile
import com.brebond.budgestify.ui.components.Message
import com.brebond.budgestify.ui.components.Notice
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.SectionTitle
import com.brebond.budgestify.ui.components.Value
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.number
import com.brebond.budgestify.ui.percent
import com.brebond.budgestify.ui.price
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import com.brebond.budgestify.ui.theme.LocalPalette
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import java.math.BigDecimal
import java.math.RoundingMode
import java.time.LocalDate

/** One Security over every Account it is held in. [value] is missing when a price or a rate is. */
private class Held(val security: Security, val value: Money?)

private fun Portfolio.held(): List<Held> = accounts.flatMap { it.positions }.groupBy { it.security.id }.values.map { positions ->
    Held(positions.first().security, positions.map(PositionValue::referenceValue).reduce { sum, value -> if (sum == null || value == null) null else sum + value })
}.sortedByDescending { it.value?.minor ?: 0 }

private fun share(part: Money, total: Money) = if (total.minor == 0L) "0" else BigDecimal(part.minor).divide(BigDecimal(total.minor), 4, RoundingMode.HALF_EVEN).toPlainString()

private val SecurityKind.hue get() = when (this) {
    SecurityKind.STOCK -> Hue.BLUE
    SecurityKind.ETF -> Hue.TEAL
    SecurityKind.FUND -> Hue.GREEN
    SecurityKind.CRYPTO -> Hue.VIOLET
    else -> Hue.SLATE
}

@Composable
private fun SecurityKind.label() = text(
    when (this) {
        SecurityKind.STOCK -> R.string.holding_kind_stock
        SecurityKind.ETF -> R.string.holding_kind_etf
        SecurityKind.FUND -> R.string.holding_kind_fund
        SecurityKind.CRYPTO -> R.string.holding_kind_crypto
        else -> R.string.holding_kind_cash
    },
)

@Composable
private fun changeColor(change: Money) = if (change.isNegative) MaterialTheme.colorScheme.error else LocalPalette.current.income

@Composable
fun PortfolioScreen() {
    val navigator = LocalNavigator.current
    // The User's own Accounts, or the joint ones of a Household that has some.
    var householdId by rememberSaveable { mutableStateOf<String?>(null) }
    val known = LocalBook.current.state.value
    val scopes = known?.households.orEmpty().filter { home -> known?.accounts.orEmpty().any { it.householdId == home.id && it.type == AccountType.INVESTMENT } }
    val data = load("portfolio/$householdId") { it.portfolio.getPortfolio(householdId) }
    LoadedPage(text(R.string.portfolio_title), data, actions = { ActionIcon(R.drawable.ic_add, text(R.string.m_op_new)) { navigator.open(Route.NewOperation()) } }) { portfolio ->
        if (scopes.isNotEmpty()) block("scope") { Choice(listOf(null to text(R.string.balances_you)) + scopes.map { it.id to it.name }, householdId) { householdId = it } }
        if (portfolio.accounts.isEmpty()) {
            block("none") { Message(R.drawable.ic_work, Hue.BLUE, text(R.string.portfolio_empty), text(R.string.m_portfolio_none), text(R.string.accounts_new), { navigator.open(Route.EditAccount()) }) }
            return@LoadedPage
        }
        val held = portfolio.held()
        block("value") {
            Column(Modifier.padding(horizontal = 4.dp)) {
                Text("${text(R.string.portfolio_value)} · ${portfolio.currency}", color = MaterialTheme.colorScheme.onSurfaceVariant)
                Text(portfolio.value.text(), style = MaterialTheme.typography.displaySmall)
                val ratio = portfolio.simpleReturn?.let { " (${if (it.startsWith("-")) "" else "+"}${percent(it, 2)})" }.orEmpty()
                Text(text(R.string.m_portfolio_gain, "amount" to portfolio.gain.text(plus = true)) + ratio, color = changeColor(portfolio.gain))
            }
        }
        if (portfolio.incomplete > 0) block("incomplete") { Notice(R.drawable.ic_warning, text(R.string.m_portfolio_incomplete, "count" to portfolio.incomplete)) }
        val kinds = held.filter { (it.value?.minor ?: 0) > 0 }.groupBy { it.security.kind }.mapValues { (_, all) -> all.mapNotNull { it.value }.reduce(Money::plus) }.toList().sortedByDescending { it.second.minor }
        if (kinds.isNotEmpty()) block("kinds") {
            val total = kinds.map { it.second }.reduce(Money::plus)
            GroupCard {
                Column(Modifier.padding(16.dp), Arrangement.spacedBy(12.dp)) {
                    Text(text(R.string.m_portfolio_split), style = MaterialTheme.typography.titleMedium)
                    Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(3.dp)) {
                        for ((kind, value) in kinds) Box(Modifier.weight(value.shareOf(total).coerceAtLeast(0.02f)).height(12.dp).clip(CircleShape).background(kind.hue.colors.solid))
                    }
                    val words = kinds.map { (kind, value) -> "${kind.label()} ${percent(share(value, total))}" }
                    Text(words.joinToString("  ·  "), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
        }
        if (held.isNotEmpty()) block("held") {
            Column {
                SectionTitle(text(R.string.m_portfolio_securities))
                Rows(held) { item ->
                    val cash = item.security.kind == SecurityKind.CASH
                    ListRow(
                        if (cash) text(R.string.holding_kind_cash) else item.security.symbol, subtitle = item.security.name.takeIf { !cash && it != item.security.symbol },
                        leading = { if (cash) MenuTile(R.drawable.ic_payments, Hue.SLATE) else SymbolAvatar(item.security) }, onClick = { navigator.open(Route.Holding(item.security.id)) },
                    ) { item.value?.let { Amount(it, note = percent(share(it, portfolio.value))) } ?: Value("—") }
                }
            }
        }
        block("operation") { Footnote(text(R.string.m_portfolio_how)) }
    }
}

@Composable
private fun SymbolAvatar(security: Security) = Avatar(security.symbol, security.symbol.sumOf { it.code }, letters = 2)

private enum class Range(val months: Long?, val label: Int) {
    M1(1, R.string.holding_range_1m), M3(3, R.string.holding_range_3m), M6(6, R.string.holding_range_6m), Y1(12, R.string.holding_range_1y), Y5(60, R.string.holding_range_5y), ALL(null, R.string.holding_range_all)
}

private class HoldingData(val holding: HoldingDetail, val prices: List<SecurityPrice>)

@Composable
fun HoldingScreen(securityId: String) {
    val navigator = LocalNavigator.current
    val act = rememberAct()
    var range by rememberSaveable { mutableStateOf(Range.Y1) }
    var opened by remember { mutableStateOf<Operation?>(null) }
    val known = LocalBook.current.state.value
    val households = known?.households.orEmpty().map { it.id }
    val data = load("holding/$securityId/$range") { api ->
        coroutineScope {
            val prices = async { api.portfolio.listSecurityPrices(securityId, from = range.months?.let { LocalDate.now().minusMonths(it).toString() }) }
            HoldingData(findHolding(api, securityId, households), prices.await())
        }
    }
    val security = data.state.value?.holding?.security
    LoadedPage(security?.symbol ?: text(R.string.holding_title), data, actions = { ActionIcon(R.drawable.ic_add, text(R.string.m_op_new)) { navigator.open(Route.NewOperation(data.state.value?.holding?.accounts?.firstOrNull()?.accountId, securityId)) } }) { loaded ->
        val holding = loaded.holding
        val currency = holding.security.currency
        block("price") {
            Column(Modifier.padding(horizontal = 4.dp)) {
                Text(holding.security.name, color = MaterialTheme.colorScheme.onSurfaceVariant)
                Text(holding.price?.let { price(it.price, currency) } ?: text(R.string.m_holding_noPrice), style = MaterialTheme.typography.displaySmall)
                val now = holding.price
                val before = holding.previousPrice
                if (now != null && before != null) {
                    val change = BigDecimal(now.price) - BigDecimal(before.price)
                    val ratio = holding.dayChangeRatio?.let { " (${if (it.startsWith("-")) "" else "+"}${percent(it, 2)})" }.orEmpty()
                    val words = if (now.date == LocalDate.now().toString()) R.string.m_holding_today else R.string.m_holding_lastDay
                    Text(text(words, "amount" to price(change.toPlainString(), currency, plus = true)) + ratio, color = if (change.signum() < 0) MaterialTheme.colorScheme.error else LocalPalette.current.income)
                }
            }
        }
        block("history") {
            GroupCard {
                val points = loaded.prices
                if (points.size < 2) Footnote(text(R.string.holding_history_few), Modifier.padding(16.dp))
                else LineChart(
                    points.map { BigDecimal(it.price).movePointRight(4).toLong() }, MaterialTheme.colorScheme.primary,
                    text(R.string.m_holding_chart, "from" to price(points.first().price, currency), "to" to price(points.last().price, currency)),
                )
                Choice(Range.entries.map { it to text(it.label) }, range, Modifier.padding(16.dp)) { range = it }
            }
        }
        block("figures") {
            val hidden = LocalHideAmounts.current
            val figures = listOfNotNull(
                text(R.string.m_holding_quantity) to if (hidden) HIDDEN_AMOUNT else number(holding.quantity),
                holding.value?.let { text(R.string.portfolio_value) to it.text() },
                holding.averageCost?.let { text(R.string.holding_averageCost) to price(it, currency) },
                holding.gain?.let { text(R.string.portfolio_gain) to it.text(plus = true) },
            )
            Rows(figures, inset = 16.dp) { (name, figure) ->
                val gain = holding.gain.takeIf { name == text(R.string.portfolio_gain) }
                ListRow(name) { Text(figure, style = MaterialTheme.typography.bodyLarge, color = gain?.let { changeColor(it) } ?: MaterialTheme.colorScheme.onSurface) }
            }
        }
        if (holding.accounts.size > 1) block("accounts") {
            Column {
                SectionTitle(text(R.string.holding_accounts))
                Rows(holding.accounts, inset = 16.dp) { ListRow(it.accountName, subtitle = text(R.string.m_holding_units, "count" to number(it.position.quantity))) { it.position.value?.let { value -> Amount(value) } } }
            }
        }
        block("operations") {
            Column {
                SectionTitle(text(R.string.m_holding_operations))
                if (holding.operations.isEmpty()) Footnote(text(R.string.holding_noOperations))
                else Rows(holding.operations) { operation -> OperationRow(operation) { opened = operation } }
            }
        }
    }
    opened?.let { operation ->
        Confirm(text(R.string.m_op_delete), text(R.string.m_op_deleteBody), text(R.string.budget_scenario_delete), { opened = null }) {
            act(R.string.m_op_deleted) { it.portfolio.deleteOperation(operation.accountId, operation.id) }
        }
    }
}

/** The Security among the User's own Accounts, else in the first Household whose joint Accounts hold it. */
private suspend fun findHolding(api: Api, securityId: String, households: List<String>): HoldingDetail {
    var missing: ApiException? = null
    for (scope in listOf(null) + households) try {
        return api.portfolio.getHolding(securityId, householdId = scope)
    } catch (e: ApiException) {
        if (e.status != 404) throw e
        missing = missing ?: e
    }
    throw missing!!
}

@Composable
fun OperationKind.label() = text(
    when (this) {
        OperationKind.BUY -> R.string.m_op_buy
        OperationKind.SELL -> R.string.m_op_sell
        OperationKind.DIVIDEND -> R.string.m_op_dividend
        OperationKind.INTEREST -> R.string.m_op_interest
        OperationKind.FEE -> R.string.m_op_fee
        OperationKind.CONTRIBUTION -> R.string.m_op_contribution
        OperationKind.WITHDRAWAL -> R.string.m_op_withdrawal
        else -> R.string.m_op_split
    },
)

@Composable
private fun OperationRow(operation: Operation, onClick: () -> Unit) {
    val out = operation.kind == OperationKind.SELL || operation.kind == OperationKind.WITHDRAWAL || operation.kind == OperationKind.DIVIDEND
    val units = operation.quantity?.let { text(R.string.m_holding_units, "count" to number(it)) }
    ListRow(operation.kind.label(), subtitle = listOfNotNull(shortDate(LocalDate.parse(operation.date)), units).joinToString(" · "), leading = { MenuTile(if (out) R.drawable.ic_arrow_upward else R.drawable.ic_arrow_downward, if (out) Hue.ORANGE else Hue.GREEN) }, onClick = onClick) { Amount(operation.amount) }
}
