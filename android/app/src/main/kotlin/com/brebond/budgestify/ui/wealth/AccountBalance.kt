package com.brebond.budgestify.ui.wealth

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.Account
import com.brebond.budgestify.api.models.GetAccountProjection200Response
import com.brebond.budgestify.api.models.TransactionPage
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.ui.components.Amount
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.DueRow
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.LineChart
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.MainButton
import com.brebond.budgestify.ui.components.Point
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.SectionTitle
import com.brebond.budgestify.ui.components.dueSoon
import com.brebond.budgestify.ui.day
import com.brebond.budgestify.ui.decimalSeparator
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.rememberDone
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import java.time.LocalDate

/** The balance at the end of each day since [from], worked back from today's by taking away what moved since. Empty when nothing did. */
fun Account.past(page: TransactionPage, from: LocalDate, today: LocalDate): List<Pair<LocalDate, Money>> {
    val last = page.transactions.lastOrNull() ?: return emptyList()
    // The page may stop before [from]: the oldest day it holds is then cut in the middle.
    val oldest = if (page.nextCursor == null) from else LocalDate.parse(last.date).plusDays(1)
    val moved = page.transactions.groupBy({ it.date }, { it.amount })
    val days = mutableListOf<Pair<LocalDate, Money>>()
    var left = balance
    var day = today
    while (day >= oldest) {
        days += day to left
        left = moved[day.toString()].orEmpty().fold(left, Money::minus)
        day = day.minusDays(1)
    }
    return days.asReversed()
}

@Composable
fun PastBalance(days: List<Pair<LocalDate, Money>>) = GroupCard {
    Text(text(R.string.m_account_past), Modifier.padding(start = 16.dp, end = 16.dp, top = 16.dp), style = MaterialTheme.typography.titleMedium)
    LineChart(
        days.map { (day, balance) -> Point(day, balance.minor, balance.text()) }, MaterialTheme.colorScheme.primary,
        text(R.string.m_account_pastChart, "from" to days.first().second.text(), "to" to days.last().second.text()),
    )
}

/** What the Account should hold over the next weeks, from what is planned on it. */
@Composable
fun Projection(projection: GetAccountProjection200Response) {
    val navigator = LocalNavigator.current
    Column {
        SectionTitle(text(R.string.projection_title))
        GroupCard {
            val points = projection.points
            if (points.size > 1) LineChart(points.map { Point(LocalDate.parse(it.date), it.balance.minor, it.balance.text()) }, Hue.BLUE.colors.solid, text(R.string.m_account_projection, "amount" to points.last().balance.text()))
            Column(Modifier.padding(16.dp), Arrangement.spacedBy(4.dp)) {
                val low = projection.lowest
                Text(
                    text(R.string.projection_lowest, "amount" to low.balance.text(), "date" to shortDate(LocalDate.parse(low.date))), style = MaterialTheme.typography.titleMedium,
                    color = if (low.balance.isNegative) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurface,
                )
                Text(text(R.string.projection_hint), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            for (item in projection.items.take(5)) {
                RowDivider(72.dp)
                DueRow(item, dueSoon(item)) { navigator.open(Route.Due(item.chargeId, item.date)) }
            }
        }
        if (projection.notIncluded > 0) Footnote(text(R.string.projection_notIncluded, "count" to projection.notIncluded))
        if (projection.overdue > 0) Footnote(text(R.string.projection_overdue, "count" to projection.overdue))
    }
}

/** What the bank says the Account holds, and how to agree with it again. */
@Composable
fun BankBalance(account: Account, manage: Boolean) {
    val act = rememberAct()
    val bank = account.bankBalance ?: return
    GroupCard {
        ListRow(text(R.string.m_account_bankSays), subtitle = account.bankBalanceAsOf?.let { text(R.string.accounts_bank_asOf, "date" to shortDate(it.day())) }) { Amount(bank) }
        val drift = account.drift
        if (account.historyLoading == true) Footnote(text(R.string.accounts_drift_loading), Modifier.padding(horizontal = 8.dp))
        else if (drift != null && !drift.isZero) {
            // The same as now: only lines typed these last days differ, there is nothing to align.
            val opening = account.alignOpeningBalance?.takeIf { it != account.openingBalance }
            val lasting = account.driftPersistent == true
            RowDivider()
            Column(Modifier.padding(16.dp), Arrangement.spacedBy(8.dp)) {
                Row(horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
                    if (lasting) Icon(painterResource(R.drawable.ic_warning), null, tint = Hue.YELLOW.colors.ink)
                    Text(text(if (lasting) R.string.accounts_drift_title else R.string.accounts_drift_titleSoft), style = MaterialTheme.typography.titleMedium)
                }
                val words = listOf(
                    text(R.string.accounts_drift_body, "bank" to bank.text(), "ledger" to account.balance.text(), "drift" to drift.text()),
                    if (opening != null) text(R.string.accounts_drift_explain, "opening" to opening.text()) else text(R.string.accounts_drift_recentTyped),
                )
                for (line in words) Text(line, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            if (opening != null && manage) {
                RowDivider()
                TextButton({ act(R.string.accounts_drift_aligned) { it.ledger.alignAccountBalance(account.id) } }, Modifier.fillMaxWidth().heightIn(min = 56.dp), enabled = !act.busy) { Text(text(R.string.accounts_drift_align)) }
            }
        }
    }
}

/** Sets an Account kept by hand right with the balance typed. */
@Composable
fun ReadBalance(account: Account, onClose: () -> Unit) {
    val act = rememberAct()
    val done = rememberDone(act, onClose)
    val decimal = decimalSeparator(locale())
    var typed by rememberSaveable { mutableStateOf(account.balance.input(decimal)) }
    ChoiceSheet(text(R.string.m_account_read), onClose) {
        val balance = Money.parse(typed, account.currency, decimal)
        OutlinedTextField(typed, { typed = it }, Modifier.fillMaxWidth(), label = { Text(text(R.string.m_account_today)) }, singleLine = true, shape = RoundedCornerShape(16.dp), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Text))
        Footnote(text(R.string.m_account_readHow))
        MainButton(text(R.string.common_save), {
            act(R.string.accounts_saved, then = done) { it.ledger.updateAccount(account.id, account.input().copy(openingBalance = account.openingBalance + (balance!! - account.balance))) }
        }, enabled = balance != null && balance != account.balance && !act.busy)
    }
}
