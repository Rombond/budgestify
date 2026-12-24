package com.brebond.budgestify.ui.wealth

import com.brebond.budgestify.ui.dayNow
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
import androidx.compose.runtime.LaunchedEffect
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
import com.brebond.budgestify.api.models.Operation
import com.brebond.budgestify.api.models.OperationKind
import com.brebond.budgestify.api.models.Portfolio
import com.brebond.budgestify.api.models.PositionValue
import com.brebond.budgestify.api.models.PriceBackfill
import com.brebond.budgestify.api.models.Security
import com.brebond.budgestify.api.models.SecurityKind
import com.brebond.budgestify.app.graph
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.session.ApiException
import com.brebond.budgestify.ui.HIDDEN_AMOUNT
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.LocalHideAmounts
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.components.ActionIcon
import com.brebond.budgestify.ui.components.Amount
import com.brebond.budgestify.ui.components.Avatar
import com.brebond.budgestify.ui.components.Choice
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.LineChart
import com.brebond.budgestify.ui.components.Point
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
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import com.brebond.budgestify.ui.theme.LocalPalette
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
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

/** "+8,34 %". */
@Composable
private fun signedPercent(ratio: String) = (if (BigDecimal(ratio).signum() > 0) "+" else "") + percent(ratio, 2)

@Composable
private fun changeColor(change: Money) = if (change.isNegative) MaterialTheme.colorScheme.error else LocalPalette.current.income

/** What was gained over the cost, and how much of it that is. */
@Composable
fun Gain(gain: Money, ratio: String?) = Text(text(R.string.m_portfolio_gain, "amount" to gain.text(plus = true)) + ratio?.let { " (${signedPercent(it)})" }.orEmpty(), color = changeColor(gain))

@Composable
fun PortfolioScreen() {
    val navigator = LocalNavigator.current
    // The User's own Accounts, or the joint ones of a Household that has some.
    var householdId by rememberSaveable { mutableStateOf<String?>(null) }
    val known = LocalBook.current.state.value
    val scopes = known?.households.orEmpty().filter { home -> known?.accounts.orEmpty().any { it.householdId == home.id && it.type == AccountType.INVESTMENT } }
    val scope = householdId.takeIf { id -> scopes.any { it.id == id } }
    val data = load("portfolio/$scope") { it.portfolio.getPortfolio(scope) }
    LoadedPage(text(R.string.portfolio_title), data, actions = { ActionIcon(R.drawable.ic_add, text(R.string.m_op_new)) { navigator.open(Route.NewOperation()) } }, choices = {
        if (scopes.isNotEmpty()) block("scope") { Choice(listOf(null to text(R.string.balances_you)) + scopes.map { it.id to it.name }, scope) { householdId = it } }
    }) { portfolio ->
        if (portfolio.accounts.isEmpty()) {
            block("none") { Message(R.drawable.ic_work, Hue.BLUE, text(R.string.portfolio_empty), text(R.string.m_portfolio_none), text(R.string.accounts_new), { navigator.open(Route.EditAccount()) }) }
            return@LoadedPage
        }
        val held = portfolio.held()
        if (held.isEmpty()) {
            block("none") { Message(R.drawable.ic_work, Hue.BLUE, text(R.string.m_portfolio_noHolding), text(R.string.m_portfolio_noHoldingBody), text(R.string.m_op_new), { navigator.open(Route.NewOperation()) }) }
            return@LoadedPage
        }
        block("value") {
            Column(Modifier.padding(horizontal = 4.dp)) {
                Text("${text(R.string.portfolio_value)} · ${portfolio.currency}", color = MaterialTheme.colorScheme.onSurfaceVariant)
                Text(portfolio.value.text(), style = MaterialTheme.typography.displaySmall)
                Gain(portfolio.gain, portfolio.simpleReturn)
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
        block("held") {
            Column {
                SectionTitle(text(R.string.m_portfolio_securities))
                Rows(held) { item -> SecurityRow(item.security, item.value, item.value?.let { share(it, portfolio.value) }) { navigator.open(Route.Holding(item.security.id, scope)) } }
            }
        }
        block("operation") { Footnote(text(R.string.m_portfolio_how)) }
    }
}

/** A Security held: its value and its [weight] among the others. */
@Composable
fun SecurityRow(security: Security, value: Money?, weight: String?, onClick: () -> Unit) {
    val cash = security.kind == SecurityKind.CASH
    ListRow(
        if (cash) text(R.string.holding_kind_cash) else security.symbol, subtitle = security.name.takeIf { !cash && it != security.symbol },
        leading = { if (cash) MenuTile(R.drawable.ic_payments, Hue.SLATE) else SymbolAvatar(security) }, onClick = onClick,
    ) { value?.let { Amount(it, note = weight?.let { ratio -> percent(ratio) }) } ?: Value("—") }
}

@Composable
private fun SymbolAvatar(security: Security) = Avatar(security.symbol, security.symbol.sumOf { it.code }, letters = 2)

private enum class Range(val months: Long?, val label: Int) {
    M1(1, R.string.holding_range_1m), M3(3, R.string.holding_range_3m), M6(6, R.string.holding_range_6m), Y1(12, R.string.holding_range_1y), Y5(60, R.string.holding_range_5y), ALL(null, R.string.holding_range_all)
}

/** The years of prices before the Security was held: known, on their way, or not to be had. */
private enum class Years { STORED, FETCHING, UNAVAILABLE }

/** While they are [missing], asks the price provider for them once, beside the page: it can take most of a minute. */
@Composable
private fun rememberYears(securityId: String, missing: Boolean): Years {
    val graph = graph()
    var years by remember { mutableStateOf(Years.STORED) }
    LaunchedEffect(securityId, missing) {
        years = if (missing) Years.FETCHING else Years.STORED
        if (!missing) return@LaunchedEffect
        var status = PriceBackfill.Status.PENDING
        // Pending: another device or the server itself is fetching them.
        for (attempt in 0 until 10) {
            if (attempt > 0) delay(5_000)
            status = try {
                graph.api.portfolio.backfillSecurityPrices(securityId).status
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                PriceBackfill.Status.UNAVAILABLE
            }
            if (status != PriceBackfill.Status.PENDING) break
        }
        years = if (status == PriceBackfill.Status.READY || status == PriceBackfill.Status.DISABLED) Years.STORED else Years.UNAVAILABLE
        if (status == PriceBackfill.Status.READY) graph.changed()
    }
    return years
}

@Composable
fun HoldingScreen(route: Route.Holding) {
    val navigator = LocalNavigator.current
    val (securityId, householdId, accountId) = route
    var range by rememberSaveable { mutableStateOf(Range.Y1) }
    val data = load("holding/$securityId/$householdId/$accountId") { it.portfolio.getHolding(securityId, accountId = accountId, householdId = householdId) }
    val prices = load("prices/$securityId/$range") { api -> api.portfolio.listSecurityPrices(securityId, from = range.months?.let { dayNow().minusMonths(it).toString() }) }
    val known = data.state.value
    val years = rememberYears(securityId, known != null && known.priceProvider != null && known.pricesBackfilled != true)
    // It was on screen, and the last of it was sold: the server knows no such holding any more.
    val gone = known != null && (data.state.error as? ApiException)?.status == 404 && navigator.current == route
    LaunchedEffect(gone) { if (gone) navigator.back() }
    val accounts = LocalBook.current.state.value
    val open = known?.accounts?.firstOrNull { accounts?.account(it.accountId)?.archived == false }?.accountId
    LoadedPage(known?.security?.symbol ?: text(R.string.holding_title), data, actions = {
        if (open != null) ActionIcon(R.drawable.ic_add, text(R.string.m_op_new)) { navigator.open(Route.NewOperation(open, securityId)) }
    }) { holding ->
        val currency = holding.security.currency
        block("price") {
            Column(Modifier.padding(horizontal = 4.dp)) {
                Text(listOfNotNull(holding.security.name, book.account(accountId)?.name).joinToString(" · "), color = MaterialTheme.colorScheme.onSurfaceVariant)
                val now = holding.price
                Text(now?.let { price(it.price, currency) } ?: text(R.string.m_holding_noPrice), style = MaterialTheme.typography.displaySmall)
                if (now != null) {
                    val today = now.date == dayNow().toString()
                    holding.dayChange?.let { change ->
                        val ratio = holding.dayChangeRatio?.let { " (${signedPercent(it)})" }.orEmpty()
                        Text(text(if (today) R.string.m_holding_today else R.string.m_holding_lastDay, "amount" to change.text(plus = true)) + ratio, color = changeColor(change))
                    }
                    if (!today) Text(text(R.string.invest_source_asOf, "date" to shortDate(LocalDate.parse(now.date))), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                if (holding.incomplete) Text(text(R.string.invest_incomplete_hint), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.error)
            }
        }
        block("history") {
            GroupCard {
                if (years == Years.FETCHING && (prices.state.value?.size ?: 0) < 2) Waiting(text(R.string.holding_history_loading))
                else Curve(prices, R.string.holding_history_few) { points ->
                    LineChart(
                        points.map { Point(LocalDate.parse(it.date), BigDecimal(it.price).movePointRight(4).toLong(), price(it.price, currency)) }, MaterialTheme.colorScheme.primary,
                        text(R.string.m_holding_chart, "from" to price(points.first().price, currency), "to" to price(points.last().price, currency)),
                    )
                }
                Choice(Range.entries.map { it to text(it.label) }, range, Modifier.padding(16.dp)) { range = it }
                if (years == Years.UNAVAILABLE) Footnote(text(R.string.holding_history_unavailable), Modifier.padding(start = 8.dp, end = 8.dp, bottom = 8.dp))
            }
        }
        block("figures") {
            // The price of a Security is public, not what is held of it nor what it cost.
            val hidden = LocalHideAmounts.current
            val plain = MaterialTheme.colorScheme.onSurface
            val figures = listOfNotNull(
                Triple(R.string.m_holding_quantity, if (hidden) HIDDEN_AMOUNT else number(holding.quantity), plain),
                holding.value?.let { Triple(R.string.portfolio_value, it.text(), plain) },
                holding.averageCost?.let { Triple(R.string.holding_averageCost, if (hidden) HIDDEN_AMOUNT else price(it, currency), plain) },
                Triple(R.string.portfolio_cost, if (holding.costUnknown == true) text(R.string.invest_costUnknown) else holding.costBasis.text(), plain),
                holding.gain?.let { Triple(R.string.portfolio_gain, it.text(plus = true), changeColor(it)) },
                holding.simpleReturn?.let { Triple(R.string.invest_col_return, signedPercent(it), plain) },
            )
            Rows(figures, inset = 16.dp) { (name, figure, color) -> ListRow(text(name)) { Text(figure, style = MaterialTheme.typography.bodyLarge, color = color) } }
        }
        if (holding.accounts.size > 1) block("accounts") {
            Column {
                SectionTitle(text(R.string.holding_accounts))
                Rows(holding.accounts, inset = 16.dp) {
                    ListRow(it.accountName, subtitle = text(R.string.m_holding_units, "count" to number(it.position.quantity)), chevron = true, onClick = { navigator.open(Route.Holding(securityId, accountId = it.accountId)) }) { it.position.value?.let { value -> Amount(value) } }
                }
            }
        }
        block("operations") {
            Column {
                SectionTitle(text(R.string.m_holding_operations))
                if (holding.operations.isEmpty()) Footnote(text(R.string.holding_noOperations))
                else Rows(holding.operations.sortedBy { it.date }.asReversed()) { operation -> OperationRow(operation) { navigator.open(Route.NewOperation(operation.accountId, operationId = operation.id, last = holding.operations.size == 1)) } }
            }
        }
    }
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
fun OperationRow(operation: Operation, named: Boolean = false, onClick: () -> Unit) {
    // Those of an archived Account can only be read.
    val open = book.account(operation.accountId)?.archived == false
    val split = operation.kind == OperationKind.SPLIT
    val out = operation.kind == OperationKind.SELL || operation.kind == OperationKind.WITHDRAWAL || operation.kind == OperationKind.FEE
    val units = operation.quantity?.takeIf { !split }?.let { text(R.string.m_holding_units, "count" to number(it)) }
    ListRow(operation.kind.label(), subtitle = listOfNotNull(operation.security?.symbol.takeIf { named }, shortDate(LocalDate.parse(operation.date)), units).joinToString(" · "), leading = { MenuTile(if (split) R.drawable.ic_call_split else if (out) R.drawable.ic_arrow_upward else R.drawable.ic_arrow_downward, if (out) Hue.ORANGE else Hue.GREEN) }, onClick = onClick.takeIf { open }) {
        if (split) Text("× ${number(operation.quantity ?: "1")}", style = MaterialTheme.typography.bodyLarge) else Amount(operation.amount.abs())
    }
}
