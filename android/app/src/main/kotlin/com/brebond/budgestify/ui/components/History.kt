package com.brebond.budgestify.ui.components

import androidx.compose.runtime.Composable
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.AuditEntry
import com.brebond.budgestify.session.Api
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.explanation
import com.brebond.budgestify.ui.fullDate
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.text
import androidx.compose.ui.unit.dp
import java.time.ZoneId

/** Who changed something, and when. */
@Composable
fun HistorySheet(key: String, onClose: () -> Unit, read: suspend (Api) -> List<AuditEntry>) {
    val history = load("history/$key", read).state
    val names = book.members.values.flatten().associate { it.userId to it.displayName } + (book.me.id to text(R.string.balances_you))
    ChoiceSheet(text(R.string.history_title), onClose) {
        val entries = history.value
        when {
            entries == null -> Footnote(text(history.error?.explanation() ?: R.string.common_loading))
            entries.isEmpty() -> Footnote(text(R.string.history_empty))
            else -> Rows(entries, inset = 16.dp) { entry ->
                val day = fullDate(entry.at.atZoneSameInstant(ZoneId.systemDefault()).toLocalDate())
                val who = entry.actorId?.let { names[it] ?: text(R.string.history_unknown) } ?: text(R.string.history_connector)
                ListRow(text(entry.action.label()), subtitle = text(R.string.history_by, "name" to who, "date" to day))
            }
        }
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
