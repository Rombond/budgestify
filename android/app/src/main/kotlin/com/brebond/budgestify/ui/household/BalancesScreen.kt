package com.brebond.budgestify.ui.household

import com.brebond.budgestify.ui.dayNow
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.apis.LedgerApi.OwnerListTransactions
import com.brebond.budgestify.api.models.BalanceIssue
import com.brebond.budgestify.api.models.Balances
import com.brebond.budgestify.api.models.MatchRequest
import com.brebond.budgestify.api.models.Settlement
import com.brebond.budgestify.api.models.SettlementInput
import com.brebond.budgestify.api.models.SettlementStatus
import com.brebond.budgestify.api.models.Transaction
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.canManage
import com.brebond.budgestify.ui.components.ActionIcon
import com.brebond.budgestify.ui.components.AmountField
import com.brebond.budgestify.ui.components.Avatar
import com.brebond.budgestify.ui.components.Chevron
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.Confirm
import com.brebond.budgestify.ui.components.CurrencySheet
import com.brebond.budgestify.ui.components.DateDialog
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.FormPage
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.MainButton
import com.brebond.budgestify.ui.components.PickRow
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.SectionTitle
import com.brebond.budgestify.ui.components.TransactionRow
import com.brebond.budgestify.ui.components.Amount
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.components.clickableRow
import com.brebond.budgestify.ui.components.currencyName
import com.brebond.budgestify.ui.components.largeText
import com.brebond.budgestify.ui.components.rowTitle
import com.brebond.budgestify.ui.dayShort
import com.brebond.budgestify.ui.decimalSeparator
import com.brebond.budgestify.ui.explanation
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.rememberTyped
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.LocalPalette
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import java.time.LocalDate

/** What the Members are called, "Toi" for the User. */
class Names(private val balances: Balances, private val me: String, private val you: String) {
    operator fun get(id: String) = if (id == me) you else plain(id)
    fun plain(id: String) = balances.members.firstOrNull { it.memberId == id }?.name ?: "?"
    fun index(id: String) = balances.members.indexOfFirst { it.memberId == id }.coerceAtLeast(0)
}

@Composable
fun names(balances: Balances) = Names(balances, book.me.id, text(R.string.balances_you))

/**
 * Whether the User can answer for one of [acting], as the server decides: they are that Member, or an admin and that one
 * is a Guest or has left; an admin never does it against themselves ([counter]).
 */
@Composable
private fun Balances.mayAct(householdId: String, acting: List<String>, counter: String? = null): Boolean {
    val me = book.me.id
    val cannotAnswer = acting.any { id -> members.firstOrNull { it.memberId == id }.let { it == null || it.guest || it.former } }
    return me in acting || cannotAnswer && counter != me && book.canManage(householdId)
}

/** Whether the User can record this payment: their own, what someone owes them, or as an admin that of a Guest. */
@Composable
fun Balances.maySettle(householdId: String, from: String, to: String?) = to == book.me.id || mayAct(householdId, listOf(from))

/** A row whose words matter to the last one: they go on as many lines as they need. */
@Composable
fun LongRow(title: String, about: String, aboutColor: Color, chevron: Boolean = false, onClick: (() -> Unit)? = null, trailing: (@Composable () -> Unit)? = null) {
    val large = largeText
    Row(Modifier.fillMaxWidth().clickableRow(onClick).heightIn(min = 68.dp).padding(horizontal = 16.dp, vertical = 10.dp), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            Text(title, style = rowTitle)
            Text(about, style = MaterialTheme.typography.bodyMedium, color = aboutColor)
            if (large) trailing?.invoke()
        }
        if (!large) trailing?.invoke()
        if (chevron) Chevron()
    }
}

/** The lines and [settlements] left out of the balances, and why: the figures are not complete without them. */
@Composable
fun Issues(balances: Balances, settlements: List<Settlement> = emptyList()) {
    val navigator = LocalNavigator.current
    val names = names(balances)
    Column {
        SectionTitle(text(R.string.balances_incomplete_title))
        Rows(balances.unconverted + balances.unresolved, inset = 16.dp) { issue ->
            val settlement = settlements.firstOrNull { it.id == issue.settlementId }
            val title = when {
                issue.transactionId != null -> text(R.string.balances_issue_line)
                settlement != null -> text(R.string.balances_issue_settlement, "parties" to text(R.string.settlements_fromTo, "from" to names[settlement.fromMemberId], "to" to names[settlement.toMemberId]))
                else -> text(R.string.balances_issue_settlementOther)
            }
            val reason = text(when (issue.reason) {
                BalanceIssue.Reason.NO_INCOME -> R.string.balances_reason_no_income
                BalanceIssue.Reason.NO_RATE -> R.string.balances_reason_no_rate
                else -> R.string.balances_reason_invalid_rule
            }).replaceFirstChar(Char::titlecase)
            LongRow(title, reason, MaterialTheme.colorScheme.error, chevron = issue.transactionId != null, onClick = issue.transactionId?.let { { navigator.open(Route.TransactionDetail(it)) } }) {
                issue.amount?.let { Amount(it, plus = true) }
            }
        }
        Footnote(text(R.string.balances_incomplete_description))
    }
}

@Composable
fun BalancesScreen(householdId: String) {
    val navigator = LocalNavigator.current
    val act = rememberAct()
    var opened by rememberSaveable { mutableStateOf<String?>(null) }
    val data = load("balances/$householdId") { api ->
        coroutineScope {
            val balances = async { api.sharing.getBalances(householdId) }
            balances.await() to api.sharing.listSettlements(householdId)
        }
    }
    LoadedPage(text(R.string.balances_title), data, actions = { ActionIcon(R.drawable.ic_add, text(R.string.settlements_new_title)) { navigator.open(Route.SettleUp(householdId)) } }) { (balances, settlements) ->
        if (!balances.complete) block("issues") { Issues(balances, settlements) }
        block("members") {
            val names = names(balances)
            Rows(balances.members.sortedByDescending { it.net.minor }) { member ->
                val state = text(if (member.net.minor == 0L) R.string.balances_settled else if (member.net.isNegative) R.string.balances_owes else R.string.balances_isOwed).replaceFirstChar(Char::titlecase)
                ListRow(names[member.memberId], subtitle = if (member.former) "$state · ${text(R.string.balances_former)}" else state, leading = { Avatar(member.name, names.index(member.memberId)) }) {
                    Text(member.net.text(plus = true), style = MaterialTheme.typography.titleMedium, color = if (member.net.isNegative) MaterialTheme.colorScheme.error else LocalPalette.current.income)
                }
            }
        }
        block("suggested") {
            Column {
                val names = names(balances)
                SectionTitle(text(R.string.balances_suggestions))
                if (balances.suggestions.isEmpty()) Footnote(text(R.string.balances_noSuggestions))
                Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    for (debt in balances.suggestions) GroupCard {
                        ListRow(text(R.string.settlements_fromTo, "from" to names[debt.fromMemberId], "to" to names[debt.toMemberId])) { Text(debt.amount.text(), style = MaterialTheme.typography.titleMedium) }
                        if (balances.maySettle(householdId, debt.fromMemberId, debt.toMemberId)) MainButton(text(R.string.m_household_settle), { navigator.open(Route.SettleUp(householdId, debt.fromMemberId, debt.toMemberId)) }, Modifier.padding(start = 16.dp, end = 16.dp, bottom = 16.dp))
                    }
                }
            }
        }
        block("settlements") {
            Column {
                val names = names(balances)
                SectionTitle(text(R.string.settlements_title))
                if (settlements.isEmpty()) Footnote(text(R.string.settlements_empty))
                else Rows(settlements) { settlement ->
                    ListRow(
                        text(R.string.settlements_fromTo, "from" to names[settlement.fromMemberId], "to" to names[settlement.toMemberId]), chevron = true, onClick = { opened = settlement.id },
                        subtitle = "${shortDate(LocalDate.parse(settlement.date))} · ${settlementStatus(settlement.status)}", leading = { Avatar(names.plain(settlement.fromMemberId), names.index(settlement.fromMemberId)) },
                    ) { Amount(settlement.amount) }
                }
                Footnote(text(R.string.m_balances_joint))
            }
        }
    }
    val (balances, settlements) = data.state.value ?: return
    if (LocalBook.current.state.value == null) return // after the app was stopped, the balances can come back first
    val settlement = settlements.firstOrNull { it.id == opened } ?: return
    SettlementSheet(settlement, balances) { opened = null }
}

@Composable
private fun settlementStatus(status: SettlementStatus) = text(
    when (status) {
        SettlementStatus.CONFIRMED -> R.string.settlements_status_confirmed
        SettlementStatus.CANCELLED -> R.string.settlements_status_cancelled
        else -> R.string.settlements_status_paid
    },
)

/** The one who was paid confirms it; until then either can cancel it, then only they can. A line of the bank can show it too. */
@Composable
private fun SettlementSheet(settlement: Settlement, balances: Balances, onClose: () -> Unit) {
    val names = names(balances)
    val act = rememberAct()
    var linking by rememberSaveable { mutableStateOf(false) }
    var cancelling by rememberSaveable { mutableStateOf(false) }
    val me = book.me.id
    val received = settlement.toMemberId == me
    if (linking) return LinePicker(settlement.householdId, if (received) settlement.amount else -settlement.amount, settlement.date, { linking = false; onClose() }) { line ->
        act(R.string.settlements_linked) { it.sharing.matchSettlement(settlement.id, MatchRequest(line.id)) }
    }
    val paid = settlement.status == SettlementStatus.PAID
    val linked = (if (received) settlement.transactionId else settlement.paidTransactionId) != null
    val involved = received || settlement.fromMemberId == me
    val from = settlement.fromMemberId
    val to = settlement.toMemberId
    val home = settlement.householdId
    val creditor = balances.mayAct(home, listOf(to), from)
    val cancel = if (paid) balances.mayAct(home, listOf(from, to)) else settlement.status == SettlementStatus.CONFIRMED && creditor
    ChoiceSheet(text(R.string.settlements_fromTo, "from" to names[settlement.fromMemberId], "to" to names[settlement.toMemberId]), onClose) {
        Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
            Text(settlement.amount.text(), style = MaterialTheme.typography.headlineLarge)
            Text("${shortDate(LocalDate.parse(settlement.date))} · ${settlementStatus(settlement.status)}", color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        if (paid && creditor) MainButton(text(R.string.settlements_confirm), { onClose(); act(R.string.settlements_confirmed) { it.sharing.confirmSettlement(settlement.id) } })
        if (settlement.status != SettlementStatus.CANCELLED && (involved || cancel)) GroupCard {
            if (involved && !linked) ListRow(text(R.string.settlements_match), chevron = true, onClick = { linking = true })
            else if (involved) ListRow(text(R.string.settlements_unlink), onClick = { onClose(); act(R.string.m_settle_unlinked) { it.sharing.unlinkSettlementTransaction(settlement.id) } })
            if (cancel) {
                if (involved) RowDivider()
                ListRow(text(if (paid) R.string.m_settle_cancel else R.string.settlements_reopen), titleColor = MaterialTheme.colorScheme.error, onClick = { cancelling = true })
            }
        }
    }
    if (cancelling) Confirm(text(if (paid) R.string.m_settle_cancelAsk else R.string.m_settle_reopenAsk), text(R.string.m_settle_cancelBody), text(if (paid) R.string.m_settle_cancel else R.string.settlements_reopen), { cancelling = false }) {
        onClose()
        act(if (paid) R.string.settlements_cancelled else R.string.settlements_reopened) { it.sharing.cancelSettlement(settlement.id) }
    }
}

/**
 * The User's own lines that can show the payment, as the server takes them: exactly [amount] (negative when it left), within
 * 5 days of it, on no other Household, and not already the proof of another payment.
 */
@Composable
private fun LinePicker(householdId: String, amount: Money, day: String, onClose: () -> Unit, onPick: (Transaction) -> Unit) {
    val date = LocalDate.parse(day)
    val me = book.me.id
    val lines = load("same-amount/$householdId/$amount/$day") { api ->
        coroutineScope {
            val settlements = async { api.sharing.listSettlements(householdId) }
            val own = api.ledger.listTransactions(owner = OwnerListTransactions.ME, from = date.minusDays(5).toString(), to = date.plusDays(5).toString(), limit = 200).transactions
            val taken = settlements.await().filter { it.status != SettlementStatus.CANCELLED }.flatMap { listOfNotNull(it.transactionId, it.paidTransactionId) }
            own.filter { it.amount == amount && !it.shared && it.ownerUserId == me && it.id !in taken && (it.householdId == null || it.householdId == householdId) }
        }
    }.state
    ChoiceSheet(text(R.string.settlements_match_pick), onClose) {
        val found = lines.value
        when {
            found == null -> Footnote(text(lines.error?.explanation() ?: R.string.common_loading))
            found.isEmpty() -> Footnote(text(R.string.m_settle_noLine))
            else -> Rows(found) { TransactionRow(it, about = shortDate(LocalDate.parse(it.date)), note = null) { onClose(); onPick(it) } }
        }
    }
}

private enum class Settling { DATE, LINE, FROM, TO, CURRENCY }

/** Records that a debt was paid. No money moves. */
@Composable
fun SettleUpScreen(route: Route.SettleUp) {
    val navigator = LocalNavigator.current
    val act = rememberAct()
    val decimal = decimalSeparator(locale())
    val data = load("settle/${route.householdId}") { it.sharing.getBalances(route.householdId) }.state
    val balances = data.value
    if (balances == null || LocalBook.current.state.value == null) {
        return FormPage(text(R.string.m_household_settle), text(R.string.common_save), {}, enabled = false, busy = data.loading, dirty = false) { data.error?.let { Footnote(text(it.explanation())) } }
    }
    val me = book.me.id
    val names = names(balances)
    val meant = balances.suggestions.firstOrNull { it.fromMemberId == route.fromId && it.toMemberId == route.toId } ?: balances.suggestions.firstOrNull { it.fromMemberId == me } ?: balances.suggestions.firstOrNull { it.toMemberId == me }
    var fromId by rememberTyped("fromId") { mutableStateOf(meant?.fromMemberId ?: me) }
    var toId by rememberTyped("toId") { mutableStateOf(meant?.toMemberId ?: balances.members.firstOrNull { it.memberId != me }?.memberId) }
    val before = meant?.amount?.input(decimal).orEmpty()
    var typed by rememberTyped("typed") { mutableStateOf(before) }
    val today = book.household(route.householdId)?.dayNow() ?: dayNow()
    var day by rememberTyped("day") { mutableStateOf(today.toString()) }
    var line by rememberTyped("line") { mutableStateOf<String?>(null) }
    var picking by rememberTyped("picking") { mutableStateOf<Settling?>(null) }
    // The server says what to pay in the Reference currency; a payment of one's own can be in any.
    val free = route.fromId == null
    val usual = meant?.amount?.currency ?: balances.referenceCurrency
    var currency by rememberTyped("currency") { mutableStateOf(usual) }
    val amount = Money.parse(typed, currency, decimal)?.takeIf { it.minor > 0 }
    val involved = fromId == me || toId == me
    val save = {
        val close = navigator.closing()
        var linked = true
        act(then = { close(); act.say(if (linked) R.string.settlements_recorded else R.string.m_settle_notLinked) }) { api ->
            val recorded = api.sharing.createSettlement(route.householdId, SettlementInput(toId!!, amount!!, fromId, day))
            // Recorded: whatever becomes of the link, nothing here must send the payment a second time.
            line?.takeIf { involved }?.let {
                try {
                    api.sharing.matchSettlement(recorded.id, MatchRequest(it))
                } catch (e: CancellationException) {
                    throw e
                } catch (_: Exception) {
                    linked = false
                }
            }
        }
    }
    val allowed = balances.maySettle(route.householdId, fromId, toId)
    FormPage(text(R.string.m_household_settle), text(if (toId == me) R.string.settlements_forgive else R.string.settlements_markPaid), save, amount != null && toId != null && toId != fromId && allowed, act.busy, typed != before || currency != usual) {
        Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(20.dp, Alignment.CenterHorizontally), Alignment.CenterVertically) {
            Avatar(names.plain(fromId), names.index(fromId), 64.dp)
            Icon(painterResource(R.drawable.ic_chevron_right), null, tint = MaterialTheme.colorScheme.onSurfaceVariant)
            Avatar(toId?.let(names::plain) ?: "?", toId?.let(names::index) ?: 1, 64.dp)
        }
        AmountField(typed, { typed = it; line = null }, currency, text(R.string.tx_field_amount))
        GroupCard {
            PickRow(text(R.string.settlements_field_from), names[fromId]) { picking = Settling.FROM }
            RowDivider()
            PickRow(text(R.string.settlements_field_to), toId?.let(names::get) ?: text(R.string.settlements_field_pick)) { picking = Settling.TO }
            RowDivider()
            PickRow(text(R.string.tx_field_date), dayShort(LocalDate.parse(day))) { picking = Settling.DATE }
            if (free) {
                RowDivider()
                PickRow(text(R.string.settlements_field_currency), currencyName(currency, locale())) { picking = Settling.CURRENCY }
            }
            if (amount != null && involved && toId != fromId) {
                RowDivider()
                PickRow(text(R.string.settlements_match), text(if (line == null) R.string.m_settle_later else R.string.m_chosen)) { picking = Settling.LINE }
            }
        }
        Footnote(text(if (!allowed) R.string.settlements_error_notAllowed else if (toId == me) R.string.m_settle_forgive else R.string.m_settle_noMoney))
    }
    val close = { picking = null }
    when (picking) {
        Settling.DATE -> DateDialog(LocalDate.parse(day), close) { day = minOf(it, today).toString(); line = null }
        Settling.LINE -> (amount ?: return).let { LinePicker(route.householdId, if (toId == me) it else -it, day, close) { found -> line = found.id } }
        Settling.CURRENCY -> CurrencySheet(currency, close) { if (it != null) currency = it; line = null }
        Settling.FROM, Settling.TO -> ChoiceSheet(text(if (picking == Settling.FROM) R.string.settlements_field_from else R.string.settlements_field_to), close) {
            Rows(balances.members) { member ->
                ListRow(names[member.memberId], leading = { Avatar(member.name, names.index(member.memberId)) }, onClick = { if (picking == Settling.FROM) fromId = member.memberId else toId = member.memberId; line = null; close() })
            }
        }
        null -> {}
    }
}
