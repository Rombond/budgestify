package com.brebond.budgestify.ui.components

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.AuditEntry
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.session.Api
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.explanation
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import java.time.LocalDate
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

/** Who changed something, when, and what was changed. */
@Composable
fun HistorySheet(key: String, onClose: () -> Unit, read: suspend (Api) -> List<AuditEntry>) {
    val history = load("history/$key", read).state
    ChoiceSheet(text(R.string.history_title), onClose) {
        val entries = history.value
        when {
            entries == null -> Footnote(text(history.error?.explanation() ?: R.string.common_loading))
            entries.isEmpty() -> Footnote(text(R.string.history_empty))
            else -> Rows(entries, inset = 16.dp) { entry -> HistoryRow(text(entry.action.label()), entry) { entry.changes().forEach { Changed(it) } } }
        }
    }
}

/** One change: [title] says it, then who made it and when, and [details] under that. */
@Composable
fun HistoryRow(title: String, entry: AuditEntry, details: @Composable () -> Unit = {}) {
    val who = entry.actorId?.let { nameOf(it) ?: text(R.string.history_unknown) } ?: text(R.string.history_connector)
    Column(Modifier.padding(16.dp).semantics(mergeDescendants = true) {}, Arrangement.spacedBy(6.dp)) {
        Column {
            Text(title, style = rowTitle)
            Text(text(R.string.history_by, "name" to who, "date" to moment(entry.at)), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        details()
    }
}

/** What a field was and is now; one of them is null when it was empty. */
class Change(val title: String, val before: String?, val after: String?)

@Composable
fun Changed(change: Change) {
    val gray = MaterialTheme.colorScheme.onSurfaceVariant
    val values = @Composable { align: TextAlign ->
        if (change.before != null) {
            val was = "${text(R.string.history_before)} ${change.before}"
            Text(change.before, Modifier.semantics { contentDescription = was }, color = gray, textAlign = align, textDecoration = TextDecoration.LineThrough, style = MaterialTheme.typography.bodyMedium)
        }
        if (change.after != null) Text(change.after, textAlign = align, style = MaterialTheme.typography.bodyMedium)
    }
    if (largeText) Column {
        Text(change.title, color = gray, style = MaterialTheme.typography.bodyMedium)
        values(TextAlign.Start)
    } else Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Text(change.title, Modifier.weight(1f), color = gray, style = MaterialTheme.typography.bodyMedium)
        Column(Modifier.weight(1.4f), horizontalAlignment = Alignment.End) { values(TextAlign.End) }
    }
}

private fun AuditEntry.Action.label() = when (this) {
    AuditEntry.Action.CREATE -> R.string.history_action_create
    AuditEntry.Action.DELETE -> R.string.history_action_delete
    AuditEntry.Action.MATCH -> R.string.history_action_match
    AuditEntry.Action.UNMATCH -> R.string.history_action_unmatch
    AuditEntry.Action.SKIP -> R.string.history_action_skip
    AuditEntry.Action.UNSKIP -> R.string.history_action_unskip
    else -> R.string.history_action_update
}

private val FIELDS = listOf(
    "name" to R.string.history_field_name, "accountId" to R.string.history_field_accountId, "amount" to R.string.history_field_amount,
    "openingBalance" to R.string.history_field_openingBalance, "date" to R.string.history_field_date, "description" to R.string.history_field_description,
    "categoryId" to R.string.history_field_categoryId, "householdId" to R.string.history_field_householdId, "ownerUserId" to R.string.history_field_owner,
    "personalChargeUserId" to R.string.history_field_personalChargeUserId, "tags" to R.string.history_field_tags, "note" to R.string.history_field_note,
    "every" to R.string.m_charge_repeat, "dayMode" to R.string.history_field_dayMode, "start" to R.string.history_field_start, "end" to R.string.history_field_end,
    "graceDays" to R.string.history_field_graceDays, "setAside" to R.string.history_field_setAside, "provisionFrom" to R.string.history_field_provisionFrom,
    "archived" to R.string.history_field_archived,
)

/** What differs between the two snapshots. A deletion only says who and when; a Due item, which one it is. */
@Composable
private fun AuditEntry.changes(): List<Change> {
    if (action == AuditEntry.Action.DELETE) return emptyList()
    val old = before as? JsonObject ?: JsonObject(emptyMap())
    val new = after as? JsonObject ?: JsonObject(emptyMap())
    if (action == AuditEntry.Action.MATCH || action == AuditEntry.Action.UNMATCH || action == AuditEntry.Action.SKIP || action == AuditEntry.Action.UNSKIP) {
        return listOfNotNull((new.words("date") ?: old.words("date"))?.let { Change(text(R.string.history_field_date), null, it) })
    }
    return FIELDS.mapNotNull { (field, title) ->
        val before = old.words(field)
        val after = new.words(field)
        if (before == after) null else Change(text(title), before, after)
    }
}

/** Of a snapshot, null when absent or empty. */
fun JsonObject.string(field: String): String? = (get(field) as? JsonPrimitive)?.contentOrNull?.ifEmpty { null }

fun JsonElement?.money(): Money? {
    val money = this as? JsonObject ?: return null
    return Money(money.string("minor")?.toLongOrNull() ?: return null, money.string("currency") ?: return null)
}

@Composable
private fun JsonObject.words(field: String): String? {
    val value = get(field)?.takeIf { it !is JsonNull } ?: return null
    val raw = string(field)
    return when (field) {
        "amount", "openingBalance" -> value.money()?.text()
        "date", "start", "end", "provisionFrom" -> raw?.let { runCatching { LocalDate.parse(it) }.getOrNull() }?.let { shortDate(it) }
        "accountId" -> book.account(raw)?.name
        "householdId" -> book.household(raw)?.name
        "categoryId" -> book.category(raw)?.path
        "ownerUserId", "personalChargeUserId" -> raw?.let { nameOf(it) }
        "tags" -> (value as? JsonArray)?.mapNotNull { (it as? JsonPrimitive)?.contentOrNull }?.joinToString(" ") { "#$it" }?.ifEmpty { null }
        "every" -> raw?.toIntOrNull()?.let { every ->
            when (string("unit")) {
                "day" -> text(R.string.recurring_rule_day, "every" to every)
                "week" -> text(R.string.m_history_weeks, "count" to every)
                "month" -> text(R.string.m_history_months, "count" to every)
                "year" -> text(R.string.m_history_years, "count" to every)
                else -> null
            }
        }
        "dayMode" -> when (raw) {
            "last_day" -> text(R.string.recurring_dayMode_last_day)
            "last_business_day" -> text(R.string.recurring_dayMode_last_business_day)
            else -> null
        }
        "archived", "setAside" -> if (raw == "true") text(R.string.history_yes) else null
        else -> raw
    }
}

@Composable
private fun nameOf(userId: String): String? = if (userId == book.me.id) text(R.string.balances_you) else book.members.values.flatten().firstOrNull { it.userId == userId }?.displayName

/** A day and its time, in few words. */
@Composable
fun moment(at: OffsetDateTime): String = DateTimeFormatter.ofLocalizedDateTime(FormatStyle.MEDIUM, FormatStyle.SHORT).withLocale(locale()).format(at.atZoneSameInstant(ZoneId.systemDefault()))
