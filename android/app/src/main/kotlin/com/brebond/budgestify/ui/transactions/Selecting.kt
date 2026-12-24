package com.brebond.budgestify.ui.transactions

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconToggleButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.CategorisationRunInput
import com.brebond.budgestify.api.models.Household
import com.brebond.budgestify.api.models.Transaction
import com.brebond.budgestify.ui.Act
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.components.ActionIcon
import com.brebond.budgestify.ui.components.CategorySheet
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.TransactionRow
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.text

/** The server takes no more in one go. */
const val MOST_SELECTED = 500

/** What [Act.outcome] is about when the selected lines were changed: the selection is over. */
const val SELECTION = "selection"

/** The ids of the selected lines; null when nothing is being selected. */
val SelectionSaver = Saver<Set<String>?, ArrayList<String>>({ ids -> ids?.let(::ArrayList) }, { it.toSet() })

/** A Transfer has no category and is not shared: it cannot be selected. */
val Transaction.selectable get() = transferId == null

/** In place of the bar of the page: how many lines are selected, all of them at once, and the way out. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SelectionBar(count: Int, all: Boolean, onAll: (Boolean) -> Unit, onClose: () -> Unit) = TopAppBar(
    {
        Text(
            if (count >= MOST_SELECTED) text(R.string.m_tx_selectFull) else text(R.string.m_tx_selected, "count" to count),
            Modifier.semantics { heading(); liveRegion = LiveRegionMode.Polite }, maxLines = 1, overflow = TextOverflow.Ellipsis,
        )
    },
    navigationIcon = { ActionIcon(R.drawable.ic_close, text(R.string.m_form_close), onClose) },
    actions = {
        val label = text(R.string.m_tx_selectAll)
        IconToggleButton(all, onAll, Modifier.semantics { contentDescription = label }) { Tick(all) }
    },
    colors = TopAppBarDefaults.topAppBarColors(containerColor = MaterialTheme.colorScheme.surfaceContainerHigh),
)

@Composable
private fun Tick(on: Boolean, modifier: Modifier = Modifier) {
    val colors = MaterialTheme.colorScheme
    Box(modifier.size(24.dp).then(if (on) Modifier.background(colors.primary, CircleShape) else Modifier.border(2.dp, colors.outline, CircleShape)), Alignment.Center) {
        if (on) Icon(painterResource(R.drawable.ic_check), null, Modifier.size(18.dp), tint = colors.onPrimary)
    }
}

@Composable
fun SelectRow(line: Transaction, on: Boolean, enabled: Boolean, onChange: (Boolean) -> Unit) {
    Row(
        Modifier.background(if (on) MaterialTheme.colorScheme.primaryContainer else Color.Transparent).toggleable(on, enabled, Role.Checkbox, onValueChange = onChange).alpha(if (enabled) 1f else 0.5f),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Tick(on, Modifier.padding(start = 16.dp))
        TransactionRow(line, onClick = null)
    }
}

/** What can be done with the selected [lines], at the bottom of the page. */
@Composable
fun SelectionActions(lines: List<Transaction>) {
    val book = LocalBook.current.state.value ?: return
    val act = rememberAct()
    var choosing by rememberSaveable { mutableStateOf(false) }
    var sharing by rememberSaveable { mutableStateOf(false) }
    // Chosen, while it is asked whether it also takes the place of those the User set.
    var categoryId by rememberSaveable { mutableStateOf<String?>(null) }
    val ids = lines.map { it.id }
    val own = lines.count { it.categoryId != null && it.categorySource == Transaction.CategorySource.USER }
    val over = { act.outcome = Act.Outcome(SELECTION, null) }
    val file = { category: String, replaceOwn: Boolean ->
        act.startRun(then = over) { CategorisationRunInput(CategorisationRunInput.Mode.LINES, transactionIds = ids, categoryId = category, replaceAutomatic = true, replaceUser = replaceOwn) }
    }
    val share = { household: Household? ->
        act.startRun({ if (household != null) text(R.string.sharing_done_with, "count" to it, "household" to household.name) else text(R.string.sharing_done_private, "count" to it) }, then = over) {
            CategorisationRunInput(CategorisationRunInput.Mode.SHARE, transactionIds = ids, shareWithHouseholdId = household?.id)
        }
    }
    val enabled = lines.isNotEmpty() && !act.busy
    Surface(color = MaterialTheme.colorScheme.surfaceContainerHigh) {
        FlowRow(Modifier.fillMaxWidth().windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom)).padding(8.dp), Arrangement.SpaceEvenly) {
            BarAction(text(R.string.tx_field_category), enabled) { choosing = true }
            if (book.shareable().isNotEmpty()) BarAction(text(R.string.tx_select_share), enabled) { sharing = true }
            if (book.households.isNotEmpty()) BarAction(text(R.string.tx_select_private), enabled) { share(null) }
        }
    }
    if (choosing) {
        // Lines of several Households, or of one and the User's own: each only takes a category of its own set.
        val homes = lines.map { it.householdId }.distinct()
        CategorySheet(
            homes.singleOrNull(), null, { choosing = false }, income = lines.isNotEmpty() && lines.none { it.amount.isNegative },
            others = if (homes.size > 1) book.households.filter { it.id in homes } else emptyList(),
        ) { picked -> if (picked != null) if (own > 0) categoryId = picked else file(picked, false) }
    }
    if (sharing) ChoiceSheet(text(R.string.tx_select_share), { sharing = false }) {
        Rows(book.shareable(), inset = 16.dp) { ListRow(it.name, onClick = { sharing = false; share(it) }) }
    }
    categoryId?.let { category ->
        Ask(
            text(R.string.tx_select_replaceUser, "count" to own), null, text(R.string.common_cancel), { categoryId = null },
            text(R.string.m_tx_replaceMine) to { file(category, true) },
            text(R.string.m_tx_keepMine) to { file(category, false) },
        )
    }
}

@Composable
private fun BarAction(label: String, enabled: Boolean, onClick: () -> Unit) = TextButton(onClick, Modifier.heightIn(min = 48.dp), enabled) { Text(label, style = MaterialTheme.typography.titleSmall) }
