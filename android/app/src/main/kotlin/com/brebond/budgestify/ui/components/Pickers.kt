@file:OptIn(ExperimentalMaterial3Api::class)

package com.brebond.budgestify.ui.components

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.SuggestionChip
import androidx.compose.material3.Surface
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
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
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
 * The categories of [householdId], or the User's own: those [suggested] first, then all of them. Typing a name that does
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
        val found = categories.all.filter { (kind == null || it.category.kind == kind) && (wanted.isEmpty() || wanted in it.path.plain()) }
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
            CategoryGrid(found, selected, pick)
        }
        for (household in others) {
            val theirs = book.categories(household.id).all.filter { wanted.isEmpty() || wanted in it.path.plain() }
            if (theirs.isNotEmpty()) Column {
                GroupTitle(household.name)
                CategoryGrid(theirs, selected, pick)
            }
        }
        // To look for lines, not to file one: nothing to create.
        if (others.isEmpty() && wanted.isNotEmpty() && found.none { it.name.plain() == wanted }) GroupCard {
            ListRow(text(R.string.m_category_create, "name" to typed.trim()), leading = { Icon(painterResource(R.drawable.ic_add), null, tint = MaterialTheme.colorScheme.primary) }, onClick = {
                var created: String? = null
                act(then = { created?.let(pick) }) { created = it.ledger.createCategory(CategoryInput(typed.trim(), householdId, kind = kind ?: if (income) CategoryKind.INCOME else null)).id }
            })
        }
    }
}

@Composable
private fun CategoryGrid(categories: List<Categories.Known>, selected: String?, onPick: (String) -> Unit) {
    val columns = if (largeText) 2 else 4
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        for (row in categories.chunked(columns)) Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(8.dp)) {
            for (known in row) {
                val chosen = known.category.id == selected
                Surface({ onPick(known.category.id) }, Modifier.weight(1f).heightIn(min = 88.dp).semantics { this.selected = chosen }, shape = RoundedCornerShape(18.dp), color = if (chosen) MaterialTheme.colorScheme.primaryContainer else LocalPalette.current.card) {
                    Column(Modifier.padding(horizontal = 4.dp, vertical = 10.dp), Arrangement.spacedBy(6.dp), Alignment.CenterHorizontally) {
                        IconTile(known.look)
                        Text(known.name, style = MaterialTheme.typography.labelMedium, textAlign = TextAlign.Center, maxLines = 2, overflow = TextOverflow.Ellipsis)
                    }
                }
            }
            repeat(columns - row.size) { Column(Modifier.weight(1f)) {} }
        }
    }
}
