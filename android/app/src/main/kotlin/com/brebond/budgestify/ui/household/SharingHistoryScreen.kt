package com.brebond.budgestify.ui.household

import android.icu.text.ListFormatter
import androidx.compose.foundation.layout.Box
import androidx.compose.runtime.Composable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.AuditEntry
import com.brebond.budgestify.api.models.Balances
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.components.Change
import com.brebond.budgestify.ui.components.Changed
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.HistoryRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.components.clickableRow
import com.brebond.budgestify.ui.components.money
import com.brebond.budgestify.ui.components.string
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.percent
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import java.math.BigDecimal
import java.time.LocalDate

/** What changed in the sharing of a Household: its default Split rule, the split of a line, the payments. */
@Composable
fun SharingHistoryScreen(householdId: String) {
    val navigator = LocalNavigator.current
    val data = load("sharing-history/$householdId") { api ->
        coroutineScope {
            val balances = async { api.sharing.getBalances(householdId) }
            api.sharing.getSharingHistory(householdId) to balances.await()
        }
    }
    LoadedPage(text(R.string.sharing_history_title), data) { (entries, balances) ->
        block("history") {
            if (entries.isEmpty()) Footnote(text(R.string.history_empty))
            else Rows(entries, inset = 16.dp) { entry ->
                val line = entry.snapshot?.takeIf { it.string("subject") == "transaction" }?.string("transactionId")
                Box(Modifier.clickableRow(line?.let { { navigator.open(Route.TransactionDetail(it)) } })) {
                    HistoryRow(entry.title(balances), entry) { entry.changes(balances).forEach { Changed(it) } }
                }
            }
        }
    }
}

/** The state it says; null when the User may not see it. */
private val AuditEntry.snapshot get() = after as? JsonObject ?: before as? JsonObject

/** Members, Guests and those who left, as the balances name them. */
@Composable
private fun Balances.who(id: String): String =
    members.firstOrNull { it.memberId == id }?.name ?: book.members.values.flatten().firstOrNull { it.userId == id }?.displayName ?: text(R.string.split_former)

@Composable
private fun AuditEntry.title(balances: Balances): String {
    val now = snapshot
    when (now?.string("subject")) {
        "default_rule" -> return text(R.string.split_default_title)
        "transaction" -> return text(R.string.balances_issue_line)
        "settlement" -> {
            val from = now.string("from")
            val to = now.string("to")
            val amount = now["amount"].money()
            val words = when (now.string("status")) {
                "paid" -> R.string.sharing_history_settlement_paid
                "confirmed" -> R.string.sharing_history_settlement_confirmed
                "cancelled" -> R.string.sharing_history_settlement_cancelled
                else -> null
            }
            if (from != null && to != null && amount != null && words != null) return text(words, "from" to balances.who(from), "to" to balances.who(to), "amount" to amount.text())
        }
    }
    return text(R.string.sharing_history_hidden)
}

@Composable
private fun AuditEntry.changes(balances: Balances): List<Change> {
    val old = before as? JsonObject
    val new = after as? JsonObject
    val subject = snapshot?.string("subject")
    if (subject != "default_rule" && subject != "transaction") return emptyList()
    // Without a rule of its own a line follows the default one.
    val usual = if (subject == "transaction") text(R.string.m_split_usual) else null
    val start = snapshot?.string("effectiveFrom")?.let { Change(text(R.string.m_sharing_from), null, shortDate(LocalDate.parse(it))) }
    val rule = Change(text(R.string.split_field_kind), old?.rule(balances) ?: usual, new?.rule(balances) ?: usual)
    val payer = Change(text(R.string.split_payer_label), old?.string("paidByMemberId")?.let { balances.who(it) }, new?.string("paidByMemberId")?.let { balances.who(it) })
    return listOfNotNull(start) + listOf(rule, payer).filter { it.before != it.after }
}

/** The rule with who takes part, and for how much. */
@Composable
private fun JsonObject.rule(balances: Balances): String? {
    val rule = get("rule") as? JsonObject ?: return null
    val shares = (rule["shares"] as? JsonArray).orEmpty().filterIsInstance<JsonObject>()
    return when (rule.string("kind")) {
        "equal" -> rule.among(text(R.string.split_kind_equal), balances)
        "income_proportional" -> rule.among(text(R.string.split_kind_income_proportional), balances)
        "fixed_shares" -> listed(shares.mapNotNull { share -> share.string("bp")?.toIntOrNull()?.let { "${balances.who(share.string("member").orEmpty())} ${percent(BigDecimal(it).movePointLeft(4).toPlainString(), digits = 2)}" } })
        "exact_amounts" -> listed(shares.mapNotNull { share -> share.money()?.let { "${balances.who(share.string("member").orEmpty())} ${it.text()}" } })
        else -> null
    }
}

@Composable
private fun JsonObject.among(kind: String, balances: Balances): String {
    val names = (get("memberIds") as? JsonArray).orEmpty().filterIsInstance<JsonPrimitive>().map { balances.who(it.content) }
    return if (names.isEmpty()) kind else text(R.string.split_summary_between, "kind" to kind, "names" to listed(names))
}

/** "Alex, Sam et Lou". */
@Composable
@ReadOnlyComposable
fun listed(words: List<String>): String = ListFormatter.getInstance(locale()).format(words)
