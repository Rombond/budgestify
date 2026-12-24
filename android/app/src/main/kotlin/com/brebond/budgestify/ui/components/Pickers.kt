@file:OptIn(ExperimentalMaterial3Api::class)

package com.brebond.budgestify.ui.components

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.SuggestionChip
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.Account
import com.brebond.budgestify.api.models.CategoryInput
import com.brebond.budgestify.api.models.CategoryKind
import com.brebond.budgestify.api.models.Household
import com.brebond.budgestify.ui.Categories
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.plain
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.LocalPalette

@Composable
fun AccountSheet(accounts: List<Account>, selected: String?, onClose: () -> Unit, all: String? = null, onPick: (Account?) -> Unit) {
    ChoiceSheet(text(R.string.tx_field_account), onClose) {
        val check = @Composable { Icon(painterResource(R.drawable.ic_check), text(R.string.m_chosen), tint = MaterialTheme.colorScheme.primary) }
        if (all != null) GroupCard { ListRow(all, onClick = { onClose(); onPick(null) }) { if (selected == null) check() } }
        Rows(accounts, inset = 64.dp) { account ->
            ListRow(account.name, subtitle = book.household(account.householdId)?.let { "${text(R.string.accounts_joint)} · ${it.name}" }, leading = { AccountTile(account) }, onClick = { onClose(); onPick(account) }) {
                if (account.id == selected) check() else Amount(account.balance)
            }
        }
    }
}

/**
 * The categories of [householdId], or the User's own: those [suggested] first, then all of them, each of the first level
 * with those under it. Typing a name that does
 * not exist offers to create it, as one of [income] when it is for money that came in. To look for lines, those of [others]
 * can be chosen too.
 */
@Composable
fun CategorySheet(householdId: String?, selected: String?, onClose: () -> Unit, suggested: List<String> = emptyList(), all: String? = null, kind: CategoryKind? = null, income: Boolean = false, others: List<Household> = emptyList(), onPick: (String?) -> Unit) {
    val categories = book.categories(householdId)
    var typed by rememberSaveable { mutableStateOf("") }
    val act = rememberAct()
    val pick = { id: String? -> onClose(); onPick(id) }
    ChoiceSheet(text(R.string.tx_field_category), onClose) {
        val field = LocalPalette.current.card
        OutlinedTextField(
            typed, { typed = it }, Modifier.fillMaxWidth(), placeholder = { Text(text(if (others.isEmpty()) R.string.m_category_search else R.string.m_category_find)) },
            leadingIcon = { Icon(painterResource(R.drawable.ic_search), null) }, singleLine = true, shape = CircleShape,
            colors = OutlinedTextFieldDefaults.colors(unfocusedContainerColor = field, focusedContainerColor = field, unfocusedBorderColor = Color.Transparent),
        )
        val wanted = typed.trim().plain()
        val found = categories.branches(wanted, kind)
        if (wanted.isEmpty()) {
            if (all != null) GroupCard { ListRow(all, onClick = { pick(null) }) { if (selected == null) Icon(painterResource(R.drawable.ic_check), text(R.string.m_chosen), tint = MaterialTheme.colorScheme.primary) } }
            val first = suggested.mapNotNull { categories[it] }.distinctBy { it.category.id }.take(4)
            if (first.isNotEmpty()) Column {
                GroupTitle(text(R.string.m_category_suggested))
                Row(Modifier.horizontalScroll(rememberScrollState()), Arrangement.spacedBy(8.dp)) {
                    for (known in first) SuggestionChip({ pick(known.category.id) }, { Text(known.name) }, icon = { Icon(painterResource(known.look.icon), null, Modifier.size(18.dp), tint = known.look.hue.colors.solid) }, shape = CircleShape)
                }
            }
        }
        if (found.isNotEmpty()) Column {
            if (others.isNotEmpty()) GroupTitle(text(R.string.balances_you)) else if (wanted.isEmpty()) GroupTitle(text(R.string.m_category_all))
            Branches(found, selected, pick)
        }
        for (household in others) {
            val theirs = book.categories(household.id).branches(wanted)
            if (theirs.isNotEmpty()) Column {
                GroupTitle(household.name)
                Branches(theirs, selected, pick)
            }
        }
        // To look for lines, not to file one: nothing to create.
        if (others.isEmpty() && wanted.isNotEmpty() && found.none { branch -> (branch.under + branch.top).any { it.name.plain() == wanted } }) GroupCard {
            ListRow(text(R.string.m_category_create, "name" to typed.trim()), leading = { Icon(painterResource(R.drawable.ic_add), null, tint = MaterialTheme.colorScheme.primary) }, onClick = {
                var created: String? = null
                act(then = { created?.let(pick) }) { created = it.ledger.createCategory(CategoryInput(typed.trim(), householdId, kind = kind ?: if (income) CategoryKind.INCOME else null)).id }
            })
        }
    }
}

/** A category of the first level, and those [under] it whatever their depth. */
private class Branch(val top: Categories.Known, val under: List<Categories.Known>)

/** Those of [kind] with [wanted] in their path. The top of a branch stays, to say where what was found belongs. */
private fun Categories.branches(wanted: String, kind: CategoryKind? = null): List<Branch> {
    val found = all.filter { wanted.isEmpty() || wanted in it.path.plain() }.groupBy { it.root }
    return all.filter { it in found && (kind == null || it.category.kind == kind) }.map { top -> Branch(top, found.getValue(top) - top) }
}

@Composable
private fun Branches(branches: List<Branch>, selected: String?, onPick: (String) -> Unit) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        for (branch in branches) GroupCard {
            val top = branch.top
            ListRow(top.name, leading = { IconTile(top.look) }, selected = top.category.id == selected, onClick = { onPick(top.category.id) }) {
                if (top.category.id == selected) Icon(painterResource(R.drawable.ic_check), null, tint = MaterialTheme.colorScheme.primary)
            }
            if (branch.under.isNotEmpty()) FlowRow(Modifier.padding(start = 16.dp, end = 16.dp, bottom = 8.dp), Arrangement.spacedBy(8.dp), Arrangement.spacedBy(if (largeText) 8.dp else 0.dp)) {
                for (known in branch.under) {
                    val chosen = known.category.id == selected
                    // Its place under the first level: "Sport", "Sport › Vélo".
                    val place = known.line.drop(1).joinToString(" › ") { it.name }
                    FilterChip(chosen, { onPick(known.category.id) }, { Text(place) }, Modifier.semantics { contentDescription = known.path }, shape = CircleShape, leadingIcon = {
                        Icon(painterResource(if (chosen) R.drawable.ic_check else known.look.icon), null, Modifier.size(18.dp), tint = if (chosen) LocalContentColor.current else known.look.hue.colors.solid)
                    })
                }
            }
        }
    }
}
