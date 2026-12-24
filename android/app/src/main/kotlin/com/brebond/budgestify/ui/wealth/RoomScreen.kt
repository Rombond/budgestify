package com.brebond.budgestify.ui.wealth

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.OperationInput
import com.brebond.budgestify.api.models.OperationKind
import com.brebond.budgestify.api.models.RoomLimitInput
import com.brebond.budgestify.api.models.RoomStatus
import com.brebond.budgestify.api.models.RoomSubtype
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.ui.components.AmountField
import com.brebond.budgestify.ui.components.Bar
import com.brebond.budgestify.ui.components.Choice
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.MainButton
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.GroupTitle
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.decimalSeparator
import com.brebond.budgestify.ui.explanation
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import java.time.LocalDate

private val KINDS = listOf(RoomSubtype.TFSA, RoomSubtype.RRSP, RoomSubtype.FHSA)

@Composable
private fun RoomSubtype.label() = text(if (this == RoomSubtype.TFSA) R.string.room_subtype_tfsa else if (this == RoomSubtype.RRSP) R.string.room_subtype_rrsp else R.string.room_subtype_fhsa)

private val RoomSubtype.hue get() = if (this == RoomSubtype.TFSA) Hue.TEAL else if (this == RoomSubtype.RRSP) Hue.BLUE else Hue.VIOLET

@Composable
fun RoomScreen() {
    val act = rememberAct()
    val year = LocalDate.now().year
    var typing by rememberSaveable { mutableStateOf(false) }
    var past by rememberSaveable { mutableStateOf(false) }
    // Said yes once: until the list is read again, a second tap would count the money twice.
    var said by remember { mutableStateOf(emptySet<String>()) }
    val data = load("room/$year") { it.portfolio.getContributionRoom(year) }
    LoadedPage(text(R.string.m_room_title), data) { rooms ->
        val used = rooms.filter { it.status != RoomStatus.Status.UNSET || it.used.minor > 0 || it.toConfirm.isNotEmpty() }
        if (used.isEmpty()) block("none") { Footnote(text(R.string.m_room_none)) }
        for (room in used) block(room.subtype.value) { RoomCard(room) }
        for (room in used) if (room.toConfirm.isNotEmpty()) block("confirm/${room.subtype.value}") {
            Column {
                GroupTitle(text(R.string.m_room_toConfirm, "kind" to room.subtype.label()))
                Rows(room.toConfirm, inset = 16.dp) { line ->
                    ListRow(line.description.ifBlank { text(R.string.tx_noDescription) }, subtitle = "${shortDate(LocalDate.parse(line.date))} · ${line.amount.text()}") {
                        TextButton({ act(R.string.m_room_confirmed, then = { said = said + line.transactionId }) { it.portfolio.createOperation(line.accountId, OperationInput(OperationKind.CONTRIBUTION, line.date, amount = line.amount)) } }, enabled = !act.busy && line.transactionId !in said) { Text(text(R.string.m_room_yes)) }
                    }
                }
            }
        }
        block("more") {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                GroupCard {
                    ListRow(text(R.string.m_room_type), chevron = true, onClick = { typing = true })
                    RowDivider()
                    ListRow(text(R.string.m_room_history), chevron = true, onClick = { past = true })
                }
                Footnote(text(R.string.m_room_how))
            }
        }
    }
    if (typing) data.state.value?.let { LimitSheet(year, it) { typing = false } }
    if (past) PastSheet(year) { past = false }
}

@Composable
private fun RoomCard(room: RoomStatus) = GroupCard {
    Column(Modifier.padding(20.dp), Arrangement.spacedBy(4.dp)) {
        Text(room.subtype.label(), style = MaterialTheme.typography.titleMedium)
        val limit = room.limit
        val left = room.remaining
        if (limit == null || left == null) {
            Text(text(R.string.room_status_unset), color = MaterialTheme.colorScheme.onSurfaceVariant)
            Text(text(R.string.room_usedAmount, "amount" to room.used.text()), style = MaterialTheme.typography.headlineSmall)
        } else {
            Text(text(if (left.isNegative) R.string.room_status_over else R.string.m_room_left), color = MaterialTheme.colorScheme.onSurfaceVariant)
            Text(left.abs().text(), style = MaterialTheme.typography.headlineLarge, color = if (left.isNegative) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurface)
            Bar(room.used.shareOf(limit), if (left.isNegative) MaterialTheme.colorScheme.error else room.subtype.hue.colors.solid, Modifier.padding(vertical = 4.dp))
            Text(text(R.string.m_room_used, "used" to room.used.text(), "limit" to limit.text()), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        if (room.notReported == true) Text(text(R.string.room_notReported), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        if (room.unconverted > 0) Text(text(R.string.m_room_unconverted, "count" to room.unconverted), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.error)
    }
}

@Composable
private fun LimitSheet(year: Int, rooms: List<RoomStatus>, onClose: () -> Unit) {
    val act = rememberAct()
    val decimal = decimalSeparator(locale())
    var kind by rememberSaveable { mutableStateOf(RoomSubtype.TFSA) }
    val room = rooms.firstOrNull { it.subtype == kind }
    var typed by rememberSaveable(kind) { mutableStateOf(room?.limit?.input(decimal).orEmpty()) }
    val currency = room?.limit?.currency ?: "CAD"
    val limit = Money.parse(typed, currency, decimal)?.takeIf { it.minor >= 0 }
    ChoiceSheet(text(R.string.m_room_type), onClose) {
        Choice(KINDS.map { it to it.label() }, kind) { kind = it }
        AmountField(typed, { typed = it }, currency, text(R.string.room_limit))
        Footnote(text(R.string.m_room_typeHint, "year" to "$year"))
        MainButton(text(R.string.common_save), { onClose(); act(R.string.room_saved) { it.portfolio.setContributionRoom(kind, year, RoomLimitInput(limit!!)) } }, enabled = limit != null && !act.busy)
    }
}

/** What was paid in over the last years. */
@Composable
private fun PastSheet(year: Int, onClose: () -> Unit) = ChoiceSheet(text(R.string.m_room_history), onClose) {
    val past = load("past-rooms/$year") { api -> coroutineScope { (0 until 6).map { async { api.portfolio.getContributionRoom(year - it) } }.awaitAll() } }.state
    val lines = past.value?.flatten()?.filter { it.used.minor > 0 }
    when {
        lines == null -> Footnote(text(past.error?.explanation() ?: R.string.common_loading))
        lines.isEmpty() -> Footnote(text(R.string.m_room_noPast))
        else -> Rows(lines, inset = 16.dp) { room -> ListRow("${room.subtype.label()} ${room.year}", subtitle = room.limit?.let { "${text(R.string.room_limit)} : ${it.text()}" }) { Text(room.used.text(), style = MaterialTheme.typography.bodyLarge) } }
    }
}
