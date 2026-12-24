package com.brebond.budgestify.ui.household

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Checkbox
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewmodel.compose.viewModel
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.AuditEntry
import com.brebond.budgestify.api.models.HouseholdKind
import com.brebond.budgestify.api.models.SplitKind
import com.brebond.budgestify.api.models.SplitRule
import com.brebond.budgestify.api.models.SplitShare
import com.brebond.budgestify.api.models.Transaction
import com.brebond.budgestify.api.models.TransactionSharingInput
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.canManage
import com.brebond.budgestify.ui.components.Avatar
import com.brebond.budgestify.ui.components.Choice
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.FormPage
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.PickRow
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.Value
import com.brebond.budgestify.ui.decimalSeparator
import com.brebond.budgestify.ui.explanation
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.percent
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.text
import java.math.BigDecimal
import java.math.RoundingMode

/** Someone who can pay a share: a Member or, in a trip, a Guest. */
class Sharer(val id: String, val name: String)

@Composable
private fun Sharer.label() = if (id == book.me.id) text(R.string.balances_you) else name

@Composable
fun splitKind(kind: SplitKind): String = text(
    when (kind) {
        SplitKind.INCOME_PROPORTIONAL -> R.string.split_kind_income_proportional
        SplitKind.FIXED_SHARES -> R.string.split_kind_fixed_shares
        SplitKind.EXACT_AMOUNTS -> R.string.split_kind_exact_amounts
        else -> R.string.split_kind_equal
    },
)

/** What is being typed of a Split rule; [rule] is null while it does not add up. */
class SplitDraft(rule: SplitRule, val sharers: List<Sharer>, val total: Money?, private val decimal: Char) {
    var kind by mutableStateOf(rule.kind)
    val named = mutableStateMapOf<String, Boolean>().apply { sharers.forEach { put(it.id, rule.memberIds.isNullOrEmpty() || it.id in rule.memberIds!!) } }
    val percents = mutableStateMapOf<String, String>().apply {
        val even = 10_000 / sharers.size.coerceAtLeast(1)
        sharers.forEachIndexed { index, sharer ->
            val points = rule.shares?.firstOrNull { it.memberId == sharer.id }?.basisPoints ?: if (rule.kind == SplitKind.FIXED_SHARES) 0 else if (index == 0) 10_000 - even * (sharers.size - 1) else even
            put(sharer.id, percentText(points))
        }
    }
    val amounts = mutableStateMapOf<String, String>().apply {
        val even = total.takeIf { rule.kind != SplitKind.EXACT_AMOUNTS }?.even(sharers.size)
        sharers.forEachIndexed { index, sharer -> put(sharer.id, (even?.get(index) ?: rule.shares?.firstOrNull { it.memberId == sharer.id }?.amount)?.input(decimal).orEmpty()) }
    }
    val included get() = named.count { it.value }

    private fun percentText(points: Int) = BigDecimal(points).movePointLeft(2).stripTrailingZeros().toPlainString().replace('.', decimal)

    /** Between two, the part of one gives the other's. */
    private fun other(id: String) = sharers.singleOrNull { it.id != id }?.id

    fun typePercent(id: String, typed: String) {
        percents[id] = typed
        if (typed.isNotBlank()) points(id)?.let { points -> other(id)?.let { percents[it] = percentText(10_000 - points) } }
    }

    fun typeAmount(id: String, typed: String) {
        amounts[id] = typed
        val left = if (typed.isBlank() || total == null) null else amount(id)?.let { total - it }
        if (left != null && !left.isNegative) other(id)?.let { amounts[it] = left.input(decimal) }
    }

    private fun points(id: String): Int? = try {
        BigDecimal(percents[id].orEmpty().ifBlank { "0" }.replace(decimal, '.')).movePointRight(2).intValueExact().takeIf { it in 0..10_000 }
    } catch (_: ArithmeticException) {
        null
    } catch (_: NumberFormatException) {
        null
    }

    /** What the percentages add up to, in hundredths; null when one is not a number. */
    val points: Int? get() = sharers.map { points(it.id) }.let { all -> if (null in all) null else all.filterNotNull().sum() }
    private fun amount(id: String) = total?.let { Money.parse(amounts[id].orEmpty().ifBlank { "0" }, it.currency, decimal) }
    val sum: Money? get() = sharers.map { amount(it.id) }.let { all -> if (null in all) null else all.filterNotNull().reduceOrNull(Money::plus) }

    val rule: SplitRule? get() = when (kind) {
        SplitKind.EQUAL, SplitKind.INCOME_PROPORTIONAL -> named.filterValues { it }.keys.let { ids -> if (ids.isEmpty()) null else SplitRule(kind, memberIds = ids.toList().takeIf { it.size < sharers.size }) }
        SplitKind.FIXED_SHARES -> if (points != 10_000) null else SplitRule(kind, shares = sharers.map { SplitShare(it.id, basisPoints = points(it.id)) }.filter { it.basisPoints != 0 })
        SplitKind.EXACT_AMOUNTS -> if (total == null || sum != total) null else SplitRule(kind, shares = sharers.map { SplitShare(it.id, amount = amount(it.id)) }.filter { it.amount?.minor != 0L })
        else -> null
    }
}

/** Equal parts that add up to it: the first ones have the cents left over. */
private fun Money.even(count: Int): List<Money> {
    var rest = this
    return (count downTo 1).map { left -> rest.per(left).also { rest -= it } }.reversed()
}

/** Keeps what is typed while the phone is turned, and while the rule is read again. */
class DraftHolder : ViewModel() {
    private var draft: SplitDraft? = null
    private var first: SplitRule? = null
    /** Who paid, in a trip. */
    var payer by mutableStateOf<String?>(null)

    fun of(payer: String? = null, make: () -> SplitDraft?): SplitDraft? = draft ?: make()?.also { draft = it; first = it.rule; this.payer = payer }
    /** The rule the draft started from, written as the draft writes it. */
    fun unchanged() = draft?.rule == first
}

/** The kinds of split, then a line per Member with their part. A default rule is always for [everyone]. On a [trip] nothing goes by income: a Guest has none. */
@Composable
fun SplitEditor(draft: SplitDraft, exact: Boolean, everyone: Boolean = false, enabled: Boolean = true, trip: Boolean = false) {
    val kinds = listOf(SplitKind.EQUAL to text(R.string.split_kind_equal), SplitKind.INCOME_PROPORTIONAL to text(R.string.m_split_income), SplitKind.FIXED_SHARES to text(R.string.m_split_free))
        .filter { !trip || it.first != SplitKind.INCOME_PROPORTIONAL || draft.kind == it.first }
    GroupCard {
        Choice(if (exact) kinds + (SplitKind.EXACT_AMOUNTS to text(R.string.m_split_exact)) else kinds, draft.kind, Modifier.padding(16.dp)) { if (enabled) draft.kind = it }
        draft.sharers.forEachIndexed { index, sharer ->
            val name = sharer.label()
            val avatar = @Composable { Avatar(sharer.name, index) }
            when (draft.kind) {
                SplitKind.FIXED_SHARES -> ListRow(name, leading = avatar) { if (!enabled) Value("${draft.percents[sharer.id]} %") else Part(draft.percents[sharer.id].orEmpty(), name, "%") { draft.typePercent(sharer.id, it) } }
                SplitKind.EXACT_AMOUNTS -> ListRow(name, leading = avatar) { Part(draft.amounts[sharer.id].orEmpty(), name, null) { draft.typeAmount(sharer.id, it) } }
                else -> if (everyone) ListRow(name, leading = avatar) {
                    if (draft.kind == SplitKind.EQUAL) Value(percent(BigDecimal.ONE.divide(BigDecimal(draft.sharers.size), 4, RoundingMode.HALF_UP).toPlainString()))
                } else ListRow(name, leading = avatar, onClick = { draft.named[sharer.id] = draft.named[sharer.id] != true }) {
                    val chosen = draft.named[sharer.id] == true
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        if (chosen && draft.kind == SplitKind.EQUAL) Value(draft.total?.per(draft.included)?.text() ?: percent(BigDecimal.ONE.divide(BigDecimal(draft.included), 4, RoundingMode.HALF_UP).toPlainString()))
                        Checkbox(chosen, null, Modifier.padding(start = 12.dp))
                    }
                }
            }
        }
    }
    when (draft.kind) {
        SplitKind.FIXED_SHARES -> Total(text(R.string.split_percentTotal, "total" to (draft.points?.let { BigDecimal(it).movePointLeft(2).stripTrailingZeros().toPlainString() } ?: "?")), draft.rule != null)
        SplitKind.EXACT_AMOUNTS -> if (draft.rule == null) Total(draft.sum?.let { text(R.string.split_amountTotal, "total" to it.text(), "expected" to draft.total?.text().orEmpty()) } ?: text(R.string.split_error_amount), false)
        SplitKind.EQUAL -> Footnote(text(R.string.split_hint_equal))
        else -> Footnote(text(R.string.m_split_incomeHint))
    }
}

@Composable
private fun Total(label: String, right: Boolean) = Text(label, Modifier.padding(horizontal = 16.dp), style = MaterialTheme.typography.bodyMedium, color = if (right) MaterialTheme.colorScheme.onSurfaceVariant else MaterialTheme.colorScheme.error)

@Composable
private fun Part(value: String, name: String, unit: String?, onChange: (String) -> Unit) = OutlinedTextField(
    value, { onChange(it.filter { char -> char.isDigit() || char == ',' || char == '.' }.take(12)) }, Modifier.width(120.dp).semantics { contentDescription = name },
    singleLine = true, suffix = unit?.let { { Text(it) } }, shape = RoundedCornerShape(12.dp), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
)

/** How one Transaction or one charge is shared, when not by the Household's default rule; and who paid it, in a trip. */
@Composable
fun SplitScreen(route: Route.Split) {
    val navigator = LocalNavigator.current
    val act = rememberAct()
    val decimal = decimalSeparator(locale())
    if (LocalBook.current.state.value == null) return
    val known = book
    val data = load("split/$route") { api ->
        val sharers = api.sharers(route.householdId)
        val usual = api.sharing.getHouseholdSplitRule(route.householdId)
        val line = route.transactionId?.let { api.ledger.getTransaction(it) }
        val sharing = route.transactionId?.let { api.sharing.getTransactionSharing(it) }
        val own = sharing?.splitRule ?: route.chargeId?.let { api.sharing.getChargeSplitRule(it).rule }
        // On a personal Account the payer is its User; on a trip's joint one, who recorded the line or an admin says who.
        val joint = line != null && known.account(line.accountId)?.householdId != null && known.trips.any { it.id == route.householdId }
        val recorded = { log: List<AuditEntry> -> log.any { it.entityType == AuditEntry.EntityType.TRANSACTION && it.action == AuditEntry.Action.CREATE && it.actorId == known.me.id } }
        val names = joint && (known.canManage(route.householdId) || recorded(api.ledger.getTransactionHistory(line.id)))
        SplitData(sharers, own ?: usual, own != null, line, sharing?.paidByMemberId, names)
    }.state
    val loaded = data.value
    val held = viewModel(key = "draft") { DraftHolder() }
    val draft = held.of(loaded?.payer) { loaded?.let { SplitDraft(it.rule, it.sharers, it.line?.amount?.abs(), decimal) } }
    val payer = held.payer
    var choosing by remember { mutableStateOf(false) }
    val save = { rule: SplitRule? ->
        act(R.string.split_saved, then = navigator.closing()) { api ->
            when {
                route.transactionId != null && rule == null && payer == null -> api.sharing.clearTransactionSharing(route.transactionId)
                route.transactionId != null -> api.sharing.setTransactionSharing(route.transactionId, TransactionSharingInput(rule, payer))
                rule == null -> api.sharing.clearChargeSplitRule(route.chargeId!!)
                else -> api.sharing.setChargeSplitRule(route.chargeId!!, rule)
            }
        }
    }
    // The usual rule left as it is stays the usual one: saved as this line's own, it would no longer follow the changes.
    FormPage(text(R.string.split_title), text(R.string.common_save), { save(draft?.rule.takeUnless { loaded?.own == false && held.unchanged() }) }, draft?.rule != null, act.busy, dirty = !held.unchanged() || payer != loaded?.payer) {
        if (draft == null || loaded == null) return@FormPage Footnote(text(data.error?.explanation() ?: R.string.common_loading))
        SplitEditor(draft, exact = loaded.line != null, trip = known.household(route.householdId)?.kind == HouseholdKind.TRIP)
        if (loaded.namesPayer) Column {
            GroupCard { PickRow(text(R.string.split_payer_label), loaded.sharers.firstOrNull { it.id == payer }?.label() ?: text(R.string.m_split_owner)) { choosing = true } }
            Footnote(text(R.string.split_payer_hint))
        }
        if (loaded.own) TextButton({ save(null) }, Modifier.fillMaxWidth().heightIn(min = 48.dp)) { Text(text(R.string.split_backToDefault)) }
    }
    if (choosing && loaded != null) ChoiceSheet(text(R.string.split_payer_label), { choosing = false }) {
        Rows(listOf<Sharer?>(null) + loaded.sharers, inset = 16.dp) { ListRow(it?.label() ?: text(R.string.m_split_owner), onClick = { held.payer = it?.id; choosing = false }) }
    }
}

private class SplitData(val sharers: List<Sharer>, val rule: SplitRule, val own: Boolean, val line: Transaction?, val payer: String?, val namesPayer: Boolean)

suspend fun com.brebond.budgestify.session.Api.sharers(householdId: String): List<Sharer> {
    val trip = ledger.getHousehold(householdId).kind == com.brebond.budgestify.api.models.HouseholdKind.TRIP
    return ledger.listMembers(householdId).map { Sharer(it.userId, it.displayName) } + if (trip) sharing.listGuests(householdId).map { Sharer(it.id, it.name) } else emptyList()
}
