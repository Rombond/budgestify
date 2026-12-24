package com.brebond.budgestify.ui.transactions

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SwipeToDismissBox
import androidx.compose.material3.SwipeToDismissBoxValue
import androidx.compose.material3.Text
import androidx.compose.material3.rememberSwipeToDismissBoxState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.CategorisationRunInput
import com.brebond.budgestify.api.models.LinkTransferRequest
import com.brebond.budgestify.api.models.Transaction
import com.brebond.budgestify.session.Api
import com.brebond.budgestify.ui.Act
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.components.CategorySheet
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.Confirm
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.TransactionRow
import com.brebond.budgestify.ui.components.isAutomatic
import com.brebond.budgestify.ui.components.title
import com.brebond.budgestify.ui.explanation
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.LocalPalette
import kotlinx.coroutines.launch
import java.time.LocalDate

/** Agrees with the category the server chose, so it is the User's from now on. */
suspend fun Api.confirmCategory(line: Transaction) {
    rules.createCategorisationRun(CategorisationRunInput(CategorisationRunInput.Mode.LINES, transactionIds = listOf(line.id), categoryId = line.categoryId, replaceAutomatic = true))
}

fun Act.categorise(line: Transaction, categoryId: String?) =
    invoke(R.string.tx_saved, undo = { it.ledger.updateTransaction(line.id, line.input()) }) { offerSimilar(it.ledger.updateTransaction(line.id, line.input().copy(categoryId = categoryId)), line.categoryId) }

/** Shares the line with a Household, or takes it back with null. The server keeps its category when there is the same one there. */
fun Act.share(line: Transaction, householdId: String?) {
    var runId: String? = null
    invoke(R.string.tx_saved, undo = { api -> runId?.let { undoRun(api, it) } ?: api.ledger.updateTransaction(line.id, line.input()) }) { api ->
        runId = api.rules.createCategorisationRun(CategorisationRunInput(CategorisationRunInput.Mode.SHARE, transactionIds = listOf(line.id), shareWithHouseholdId = householdId)).runId
        // Left as it was by the run: asked directly, the server says why.
        if (runId == null) api.ledger.updateTransaction(line.id, line.input().copy(shared = householdId != null, householdId = householdId ?: line.householdId, categoryId = null))
    }
}

enum class Asking { ACTIONS, CATEGORY, LINK, DELETE }

/** A line of the list: a swipe settles its category, a long press shows everything that can be done with it. [ask] opens what that takes. */
@Composable
fun SwipeLine(line: Transaction, ask: (Asking) -> Unit, onOpen: () -> Unit) {
    val act = rememberAct()
    val mine = line.transferId == null
    val confirm = { act(R.string.tx_saved) { it.confirmCategory(line) } }
    val scope = rememberCoroutineScope()
    val state = rememberSwipeToDismissBoxState()
    val category = text(R.string.tx_field_category)
    val good = text(R.string.m_tx_good)
    val actions = text(R.string.m_tx_actions)
    SwipeToDismissBox(
        state,
        backgroundContent = {
            val right = state.dismissDirection == SwipeToDismissBoxValue.StartToEnd
            val (color, on) = if (right) MaterialTheme.colorScheme.primary to MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.primaryContainer to MaterialTheme.colorScheme.onPrimaryContainer
            Row(Modifier.fillMaxSize().background(if (state.dismissDirection == SwipeToDismissBoxValue.Settled) Color.Transparent else color).padding(horizontal = 24.dp), if (right) Arrangement.Start else Arrangement.End, Alignment.CenterVertically) {
                Icon(painterResource(if (right) R.drawable.ic_check else R.drawable.ic_sell), null, tint = on)
                Text(if (right) good else category, Modifier.padding(start = 12.dp), color = on, style = MaterialTheme.typography.labelLarge)
            }
        },
        enableDismissFromStartToEnd = mine && line.isAutomatic, enableDismissFromEndToStart = mine,
        onDismiss = { way ->
            if (way == SwipeToDismissBoxValue.StartToEnd) confirm() else ask(Asking.CATEGORY)
            scope.launch { state.reset() } // the line stays
        },
        modifier = Modifier.semantics {
            customActions = listOfNotNull(
                CustomAccessibilityAction(actions) { ask(Asking.ACTIONS); true },
                if (mine) CustomAccessibilityAction(category) { ask(Asking.CATEGORY); true } else null,
                if (mine && line.isAutomatic) CustomAccessibilityAction(good) { confirm(); true } else null,
            )
        },
    ) {
        Row(Modifier.background(LocalPalette.current.card)) { TransactionRow(line, onLongClick = { ask(Asking.ACTIONS) }, onClick = onOpen) }
    }
}

/** What was asked for about [line]; [onSelect] starts a selection with it. On the page, not in the row: turning the phone may put the row out of sight. */
@Composable
fun LineSheet(line: Transaction, asking: Asking, onSelect: () -> Unit, ask: (Asking?) -> Unit) {
    val act = rememberAct()
    val close = { ask(null) }
    when (asking) {
        Asking.ACTIONS -> ChoiceSheet(line.title(), close) {
            GroupCard {
                if (line.transferId == null) {
                    Action(text(R.string.m_tx_changeCategory), R.drawable.ic_sell) { ask(Asking.CATEGORY) }
                    if (book.account(line.accountId)?.let { it.householdId == null } == true) for (household in book.shareable(line.householdId)) {
                        RowDivider()
                        val shared = line.shared && line.householdId == household.id
                        Action(text(if (shared) R.string.m_tx_private else R.string.tx_select_shareWith, "household" to household.name), R.drawable.ic_group) { close(); act.share(line, household.id.takeUnless { shared }) }
                    }
                    RowDivider()
                    Action(text(R.string.tx_link_open), R.drawable.ic_swap_horiz) { ask(Asking.LINK) }
                    RowDivider()
                    Action(text(R.string.m_tx_select), R.drawable.ic_check_circle) { close(); onSelect() }
                    RowDivider()
                }
                Action(text(R.string.tx_delete), R.drawable.ic_delete, danger = true) { ask(Asking.DELETE) }
            }
        }
        Asking.CATEGORY -> CategorySheet(line.householdId, line.categoryId, close, income = !line.amount.isNegative, removable = true) { act.categorise(line, it) }
        Asking.LINK -> LinkSheet(line, close, act)
        Asking.DELETE -> DeleteDialog(line, close, act) {}
    }
}

@Composable
private fun Action(label: String, icon: Int, danger: Boolean = false, onClick: () -> Unit) {
    val color = if (danger) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurface
    ListRow(label, titleColor = color, onClick = onClick) { Icon(painterResource(icon), null, tint = color) }
}

@Composable
fun DeleteDialog(line: Transaction, onClose: () -> Unit, act: Act, then: () -> Unit) =
    Confirm(text(R.string.m_tx_deleteTitle), text(if (line.transferId != null) R.string.m_tx_deleteTransfer else if (line.shared) R.string.m_tx_deleteShared else R.string.m_tx_deleteBody), text(R.string.tx_delete), onClose) {
        act(R.string.tx_deleted, then = then) { it.ledger.deleteTransaction(line.id) }
    }

/** Which line is the other side of a Transfer, or that the other Account is not in Budgestify. */
@Composable
fun LinkSheet(line: Transaction, onClose: () -> Unit, act: Act) {
    val candidates = load("candidates/${line.id}") { it.ledger.listTransferCandidates(line.id) }.state
    val link = { other: String? -> onClose(); act(R.string.tx_link_done, undo = { it.ledger.unlinkTransfer(line.id) }) { it.ledger.linkTransfer(line.id, LinkTransferRequest(other)) } }
    ChoiceSheet(text(R.string.tx_link_title), onClose) {
        val found = candidates.value.orEmpty()
        val error = candidates.error
        if (found.isEmpty()) Footnote(text(if (candidates.loading) R.string.common_loading else error?.explanation() ?: R.string.tx_link_none))
        if (found.isNotEmpty()) Rows(found) { TransactionRow(it, about = shortDate(LocalDate.parse(it.date)), note = null) { link(it.id) } }
        GroupCard { ListRow(text(R.string.tx_link_elsewhere), subtitle = text(R.string.tx_link_elsewhereHint), chevron = true, onClick = { link(null) }) }
    }
}
