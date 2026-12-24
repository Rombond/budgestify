package com.brebond.budgestify.ui.components

import com.brebond.budgestify.ui.dayNow
import androidx.compose.foundation.layout.Arrangement
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.nav.LocalNavigator
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.CapStatus
import com.brebond.budgestify.api.models.DueItem
import com.brebond.budgestify.api.models.Transaction
import com.brebond.budgestify.ui.TRANSFER
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import java.time.LocalDate
import java.time.temporal.ChronoUnit
import com.brebond.budgestify.ui.date as dateText

/** A Transaction in a list. [about] is the start of its subtitle, its category when absent; [onAccount] when every line is on the same Account. */
@Composable
fun TransactionRow(line: Transaction, about: String? = null, onAccount: Boolean = false, note: String? = lineNote(line), onLongClick: (() -> Unit)? = null, onClick: (() -> Unit)?) {
    val book = book
    val account = book.account(line.accountId)?.name ?: text(R.string.tx_otherMemberAccount)
    val category = book.category(line.categoryId)
    val kind = when {
        about != null -> about
        line.transferId != null -> text(R.string.tx_transfer)
        category != null -> category.name
        else -> null
    }
    val tags = line.tags.joinToString(" ") { "#$it" }
    ListRow(
        title = line.title(),
        subtitle = if (kind == null) text(R.string.m_tx_pickCategory) else listOfNotNull(kind, tags.ifEmpty { account.takeUnless { onAccount } }).joinToString(" · "),
        subtitleColor = if (kind == null) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
        leading = { IconTile(if (line.transferId != null) TRANSFER else book.look(line.categoryId)) },
        selected = onClick != null && LocalNavigator.current.shows(Route.TransactionDetail(line.id)), onLongClick = onLongClick, onClick = onClick,
    ) { Amount(line.amount, plus = true, note = note) }
}

@Composable
fun Transaction.title(): String = description.ifBlank { merchant ?: text(R.string.tx_noDescription) }

/** What is worth knowing at a glance: shared with a Household, or a category nobody chose. */
@Composable
private fun lineNote(line: Transaction): String? = when {
    line.personalChargeUserId != null -> text(R.string.tx_personalCharge)
    line.shared -> text(R.string.tx_shared)
    line.isAutomatic -> text(R.string.tx_auto)
    else -> null
}

/** Its category was chosen by the server and nobody confirmed it. */
val Transaction.isAutomatic
    get() = categoryId != null && categorySource in setOf(Transaction.CategorySource.LEARNED, Transaction.CategorySource.CONNECTOR, Transaction.CategorySource.BUILTIN)

@Composable
fun DueRow(item: DueItem, subtitle: String, onClick: (() -> Unit)? = null) {
    ListRow(item.chargeName, subtitle = subtitle, leading = { IconTile(book.look(book.charge(item.chargeId)?.categoryId)) }, onClick = onClick,
        subtitleColor = if (item.state == DueItem.State.OVERDUE) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
    ) { Amount(item.amount, plus = true) }
}

/** "Vendredi · dans 2 jours", "En retard · 3 déc.". */
@Composable
fun dueSoon(item: DueItem, today: LocalDate = dayNow()): String {
    val date = LocalDate.parse(item.date)
    val days = ChronoUnit.DAYS.between(today, date)
    val day = if (days in 0..6) dateText(date, "EEEE") else shortDate(date)
    val when_ = if (item.state == DueItem.State.OVERDUE) text(R.string.due_state_overdue) else if (days < 0) text(R.string.due_state_due) else text(R.string.home_due_inDays, "days" to days)
    return "$day · $when_"
}

/** A Cap: what is left, the bar, then what was spent of it. */
@Composable
fun CapRow(status: CapStatus, selected: Boolean = false, onClick: (() -> Unit)? = null) {
    val known = book.category(status.categoryId)
    val look = book.look(status.categoryId)
    val left = if (status.over) text(R.string.budget_caps_overBy, "amount" to status.remaining.abs().text()) else text(R.string.budget_caps_remaining, "amount" to status.remaining.text())
    val color = if (status.over) MaterialTheme.colorScheme.error else look.hue.colors.solid
    Row(Modifier.chosen(selected).clickableRow(onClick).padding(16.dp), verticalAlignment = Alignment.CenterVertically) {
        IconTile(look)
        Spacer(Modifier.width(16.dp))
        Column(Modifier.weight(1f)) {
            val name = @Composable { Text(known?.name.orEmpty(), style = MaterialTheme.typography.bodyLarge) }
            val rest = @Composable { Text(left, style = MaterialTheme.typography.titleMedium, color = if (status.over) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurface) }
            if (largeText) { name(); rest() } else Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) { Column(Modifier.weight(1f)) { name() }; rest() }
            Spacer(Modifier.height(8.dp))
            Bar(status.spent.shareOf(status.cap), color)
            Spacer(Modifier.height(6.dp))
            Text(text(R.string.budget_caps_spentOf, "spent" to status.spent.text(), "cap" to status.cap.text()), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}
