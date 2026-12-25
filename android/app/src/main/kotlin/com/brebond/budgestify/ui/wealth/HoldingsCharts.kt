package com.brebond.budgestify.ui.wealth

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.PositionValue
import com.brebond.budgestify.api.models.Security
import com.brebond.budgestify.api.models.SecurityKind
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.ui.components.Choice
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.LineChart
import com.brebond.budgestify.ui.components.Point
import com.brebond.budgestify.ui.components.largeText
import com.brebond.budgestify.ui.dayNow
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.percent
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import com.brebond.budgestify.ui.theme.LocalPalette
import java.time.LocalDate

/** What Securities held are made of: a slice for each of the largest, one for the others, one for cash. */
class Allocation(positions: List<PositionValue>) {
    /** [name] is null for the others and for cash, which [hue] tells apart. */
    class Slice(val name: String?, val hue: Hue, val value: Money)

    val slices: List<Slice>
    val kinds: List<Pair<SecurityKind, Money>>
    val total: Money?
    private val hues: Map<String, Hue>

    init {
        // The same Security can be in several Accounts.
        val held = positions.filter { (it.referenceValue?.minor ?: 0) > 0 }.groupBy { it.security.id }.values
            .map { same -> same.first().security to same.mapNotNull { it.referenceValue }.reduce(Money::plus) }.sortedByDescending { it.second.minor }
        val (cash, named) = held.partition { it.first.kind == SecurityKind.CASH }
        fun sum(some: List<Pair<Security, Money>>) = some.map { it.second }.reduceOrNull(Money::plus)
        hues = named.take(PALETTE.size).mapIndexed { index, (security) -> security.id to PALETTE[index] }.toMap()
        slices = named.take(PALETTE.size).map { (security, value) -> Slice(security.symbol, hues.getValue(security.id), value) } +
            listOfNotNull(sum(named.drop(PALETTE.size))?.let { Slice(null, OTHERS, it) }, sum(cash)?.let { Slice(null, Hue.SLATE, it) })
        kinds = held.groupBy { it.first.kind }.map { (kind, some) -> kind to sum(some)!! }.sortedByDescending { it.second.minor }
        total = sum(held)
    }

    /** The colour of a Security in the ring, for its row in the list. */
    fun hue(security: Security) = if (security.kind == SecurityKind.CASH) Hue.SLATE else hues[security.id] ?: OTHERS

    private companion object {
        val PALETTE = listOf(Hue.BLUE, Hue.ORANGE, Hue.TEAL, Hue.VIOLET, Hue.PINK)
        val OTHERS = Hue.YELLOW
    }
}

private enum class Span(val months: Long?, val label: Int) {
    M1(1, R.string.holding_range_1m), M3(3, R.string.holding_range_3m), M6(6, R.string.holding_range_6m), Y1(12, R.string.holding_range_1y), ALL(null, R.string.holding_range_all)
}

/** The gain over time, or what the Securities are made of: one at a time, the list stays close under it. */
@Composable
fun HoldingsCharts(allocation: Allocation, accountId: String? = null, householdId: String? = null) {
    var split by rememberSaveable { mutableStateOf(false) }
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Choice(listOf(false to text(R.string.m_portfolio_evolution), true to text(R.string.m_portfolio_split)), split) { split = it }
        GroupCard {
            Text(text(if (split) R.string.m_portfolio_split else R.string.m_portfolio_gainTitle), Modifier.padding(start = 16.dp, end = 16.dp, top = 16.dp), style = MaterialTheme.typography.titleMedium)
            if (split) Ring(allocation) else key(accountId, householdId) { GainCurve(accountId, householdId) }
        }
    }
}

@Composable
private fun GainCurve(accountId: String?, householdId: String?) {
    var span by rememberSaveable { mutableStateOf(Span.Y1) }
    val history = load("gains/$accountId/$householdId/$span") { api -> api.portfolio.getGainHistory(householdId = householdId, accountId = accountId, from = span.months?.let { dayNow().minusMonths(it).toString() }) }
    Curve(history, R.string.m_portfolio_gainFew) { days ->
        LineChart(
            days.map { Point(LocalDate.parse(it.date), it.gain.minor, it.gain.text(plus = true)) }, if (days.last().gain.isNegative) MaterialTheme.colorScheme.error else LocalPalette.current.income,
            text(R.string.m_portfolio_gainChart, "from" to days.first().gain.text(plus = true), "to" to days.last().gain.text(plus = true)), zero = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
    Choice(Span.entries.map { it to text(it.label) }, span, Modifier.padding(16.dp)) { span = it }
}

/** The ring, and its legend that says the same in words. */
@Composable
private fun Ring(allocation: Allocation) = Column(Modifier.padding(16.dp), Arrangement.spacedBy(16.dp)) {
    val total = allocation.total ?: return@Column Text(text(R.string.m_holding_noPrice), color = MaterialTheme.colorScheme.onSurfaceVariant)
    val parts = allocation.slices.map { it.hue.colors.solid to it.value.shareOf(total) }
    val ring: @Composable () -> Unit = {
        Canvas(Modifier.size(128.dp)) {
            val width = 24.dp.toPx()
            val gap = if (parts.size > 1) 3f else 0f
            var start = -90f
            for ((color, share) in parts) {
                val sweep = share * 360f
                drawArc(color, start + gap / 2, (sweep - gap).coerceAtLeast(0.5f), false, Offset(width / 2, width / 2), Size(size.width - width, size.height - width), style = Stroke(width))
                start += sweep
            }
        }
    }
    val legend: @Composable () -> Unit = {
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            for (slice in allocation.slices) Row(Modifier.fillMaxWidth().semantics(mergeDescendants = true) {}, Arrangement.spacedBy(8.dp), Alignment.CenterVertically) {
                Box(Modifier.size(12.dp).clip(CircleShape).background(slice.hue.colors.solid))
                Text(slice.name ?: text(if (slice.hue == Hue.SLATE) R.string.holding_kind_cash else R.string.m_portfolio_others), Modifier.weight(1f), maxLines = if (largeText) Int.MAX_VALUE else 1, overflow = TextOverflow.Ellipsis)
                Text(percent(share(slice.value, total)), style = MaterialTheme.typography.titleSmall)
            }
        }
    }
    // At the largest text sizes the names need the whole width.
    if (largeText) { ring(); legend() } else Row(horizontalArrangement = Arrangement.spacedBy(24.dp), verticalAlignment = Alignment.CenterVertically) { ring(); legend() }
    if (allocation.kinds.size > 1) {
        val words = allocation.kinds.map { (kind, value) -> "${kind.label()} ${percent(share(value, total))}" }
        Text(words.joinToString("  ·  "), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}
