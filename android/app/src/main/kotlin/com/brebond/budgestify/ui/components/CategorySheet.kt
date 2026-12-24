package com.brebond.budgestify.ui.components

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.SuggestionChip
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.CategoryInput
import com.brebond.budgestify.api.models.CategoryKind
import com.brebond.budgestify.api.models.Household
import com.brebond.budgestify.ui.Categories
import com.brebond.budgestify.ui.Categories.Known
import com.brebond.budgestify.ui.NO_CATEGORY
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.plain
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.LocalPalette

/**
 * The categories of [householdId], or the User's own, gone down like folders: every level is the same page, whatever the
 * depth. The first one has those [suggested], then all of them, the ones for the other kind of money apart. A search goes
 * through every level, and offers to create a name that does not exist, as one of [income] when it is for money that came in.
 * With [removable], a category there is can be taken away. Those of [others] can be chosen too. With [all], a choice for "any", it is to look for lines: none is created.
 */
@Composable
fun CategorySheet(householdId: String?, selected: String?, onClose: () -> Unit, suggested: List<String> = emptyList(), all: String? = null, kind: CategoryKind? = null, income: Boolean = false, others: List<Household> = emptyList(), removable: Boolean = false, onPick: (String?) -> Unit) {
    val own = book.categories(householdId)
    val sets = listOf(own) + others.map { book.categories(it.id) }
    val expected = kind ?: if (income) CategoryKind.INCOME else CategoryKind.EXPENSE
    var openId by rememberSaveable { mutableStateOf<String?>(null) }
    var typed by rememberSaveable { mutableStateOf("") }
    var naming by rememberSaveable { mutableStateOf(false) }
    val act = rememberAct()
    // Deleted meanwhile, it is the first level again.
    val open = sets.firstNotNullOfOrNull { it[openId] }
    val current = sets.firstNotNullOfOrNull { it[selected] }
    val searching = typed.isNotBlank()
    val pick = { id: String? -> onClose(); onPick(id) }

    // Going back up finds a level where it was left; going down starts at the top.
    val level = if (searching) SEARCH else open?.category?.id.orEmpty()
    val places = remember { mutableMapOf<String, ScrollState>() }
    val scroll = rememberSaveable(level, saver = ScrollState.Saver) { places[level] ?: ScrollState(0) }.also { places[level] = it }

    BottomSheet(onClose) {
        val focus = LocalFocusManager.current
        val down = { known: Known -> focus.clearFocus(); places.remove(known.category.id); openId = known.category.id }
        val up = { known: Known? -> openId = known?.category?.id }
        BackHandler(searching || open != null) { if (searching) typed = "" else up(open?.parent) }
        SheetBar(if (searching || open == null) text(R.string.tx_field_category) else open.name, if (searching || open == null) null else ({ up(open.parent) }), onClose)
        Column(Modifier.fillMaxWidth().weight(1f).verticalScroll(scroll).padding(horizontal = 16.dp).navigationBarsPadding().padding(bottom = 16.dp), Arrangement.spacedBy(12.dp)) {
            Search(typed, text(if (all == null) R.string.m_category_search else R.string.m_category_find)) { if (it.isBlank()) places.remove(SEARCH); typed = it }
            when {
                searching -> {
                    val name = typed.trim()
                    own.search(name, kind).let { found ->
                        // One of the same name further down is another category: only the first level could have it twice.
                        val new = all == null && own.under(null).none { (kind == null || it.category.kind == kind) && it.name.same(name) }
                        if (found.isNotEmpty() || new) Group(text(R.string.balances_you).takeIf { others.isNotEmpty() }) {
                            Lines(found, last = if (new) ({
                                NewRow(text(R.string.m_category_create, "name" to name)) {
                                    var created: String? = null
                                    act(then = { created?.let(pick) }) { created = it.ledger.createCategory(CategoryInput(name, householdId, kind = expected)).id }
                                }
                            }) else null) { FoundRow(it, current) { pick(it.category.id) } }
                        }
                    }
                    for (household in others) {
                        val found = book.categories(household.id).search(name, kind)
                        if (found.isNotEmpty()) Group(household.name) { Lines(found) { FoundRow(it, current) { pick(it.category.id) } } }
                    }
                }
                open != null -> {
                    val set = sets.first { it[open.category.id] != null }
                    Trail(open, up)
                    ChooseOpen(open, open == current) { pick(open.category.id) }
                    Group(text(R.string.m_category_inside, "name" to open.name)) {
                        Lines(set.under(open), last = if (all == null) ({ NewRow(text(R.string.m_category_newInside, "name" to open.name)) { naming = true } }) else null) { LevelRow(it, set, current, down, pick) }
                    }
                }
                else -> {
                    if (all != null) GroupCard { ListRow(all, onClick = { pick(null) }) { if (selected == null) Icon(painterResource(R.drawable.ic_check), text(R.string.m_chosen), tint = MaterialTheme.colorScheme.primary) } }
                    val first = suggested.mapNotNull { own[it] }.distinctBy { it.category.id }.take(4)
                    if (first.isNotEmpty()) Group(text(R.string.m_category_suggested)) {
                        Row(Modifier.horizontalScroll(rememberScrollState()), Arrangement.spacedBy(8.dp)) {
                            for (known in first) SuggestionChip({ pick(known.category.id) }, { Text(known.name) }, Modifier.semantics { contentDescription = known.path }, icon = { Icon(painterResource(known.look.icon), null, Modifier.size(18.dp), tint = known.look.hue.colors.solid) }, shape = CircleShape)
                        }
                    }
                    sets.forEachIndexed { index, set ->
                        val name = if (index > 0) others[index - 1].name else if (others.isNotEmpty()) text(R.string.balances_you) else null
                        val (same, other) = set.under(null).filter { kind == null || it.category.kind == kind }.partition { it.category.kind == expected }
                        val otherKind = text(if (expected == CategoryKind.INCOME) R.string.m_category_expenses else R.string.m_tx_income)
                        if (same.isNotEmpty()) Group(name ?: text(R.string.m_category_all)) { Lines(same) { LevelRow(it, set, current, down, pick) } }
                        if (other.isNotEmpty()) Group(if (name == null) otherKind else "$name · $otherKind") { Lines(other) { LevelRow(it, set, current, down, pick) } }
                    }
                    if (removable && selected != null) GroupCard { ListRow(text(R.string.tx_noCategory), leading = { IconTile(NO_CATEGORY) }, onClick = { pick(null) }) }
                }
            }
        }
    }
    if (naming && open != null) {
        // Outlives the categories read again, new one included, before the dialog closes.
        var created by remember { mutableStateOf<String?>(null) }
        TextDialog(text(R.string.m_category_newInside, "name" to open.name), "", { naming = false; created?.let(pick) }, done = null, empty = false) { api, name ->
            created = api.ledger.createCategory(CategoryInput(name, open.category.householdId, parentId = open.category.id, kind = open.category.kind)).id
        }
    }
}

private const val SEARCH = "?"

/** With no letter [plain] knows (another alphabet), the name is compared as it is. */
private fun String.same(other: String) = plain().trim().let { if (it.isEmpty()) equals(other, ignoreCase = true) else it == other.plain().trim() }

private fun String.has(wanted: String) = wanted.plain().trim().let { if (it.isEmpty()) contains(wanted, ignoreCase = true) else it in plain() }

/** Every level at once: first those whose name has it, the closest before, then those inside one whose name has it. */
private fun Categories.search(wanted: String, kind: CategoryKind?): List<Known> =
    all.filter { (kind == null || it.category.kind == kind) && it.line.any { known -> known.name.has(wanted) } }.sortedBy {
        when {
            it.name.same(wanted) -> 0
            it.name.plain().startsWith(wanted.plain().trim()) && it.name.has(wanted) -> 1
            it.name.has(wanted) -> 2
            else -> 3
        }
    }

@Composable
private fun SheetBar(title: String, onBack: (() -> Unit)?, onClose: () -> Unit) {
    Row(Modifier.fillMaxWidth().padding(horizontal = 4.dp), verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.size(48.dp)) { if (onBack != null) ActionIcon(R.drawable.ic_arrow_back, text(R.string.m_back), onBack) }
        Text(title, Modifier.weight(1f).semantics { heading(); liveRegion = LiveRegionMode.Polite }, style = MaterialTheme.typography.titleLarge, textAlign = TextAlign.Center, maxLines = 2, overflow = TextOverflow.Ellipsis)
        ActionIcon(R.drawable.ic_close, text(R.string.m_form_close), onClose)
    }
}

@Composable
private fun Search(typed: String, hint: String, onType: (String) -> Unit) {
    val field = LocalPalette.current.card
    OutlinedTextField(
        typed, onType, Modifier.fillMaxWidth(), placeholder = { Text(hint) },
        leadingIcon = { Icon(painterResource(R.drawable.ic_search), null) },
        trailingIcon = if (typed.isEmpty()) null else ({ ActionIcon(R.drawable.ic_cancel, text(R.string.tx_filter_clear)) { onType("") } }),
        singleLine = true, shape = CircleShape, keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
        colors = OutlinedTextFieldDefaults.colors(unfocusedContainerColor = field, focusedContainerColor = field, unfocusedBorderColor = Color.Transparent),
    )
}

@Composable
private fun Group(title: String?, content: @Composable () -> Unit) = Column {
    if (title != null) GroupTitle(title)
    content()
}

@Composable
private fun Lines(categories: List<Known>, last: (@Composable () -> Unit)? = null, row: @Composable (Known) -> Unit) = GroupCard {
    categories.forEachIndexed { index, known ->
        if (index > 0) RowDivider(72.dp)
        key(known.category.id) { row(known) }
    }
    if (last != null) {
        if (categories.isNotEmpty()) RowDivider(72.dp)
        last()
    }
}

/** From the first level to [open]; each one but the last goes back to it. The end shows when it is too long. */
@Composable
private fun Trail(open: Known, onOpen: (Known?) -> Unit) = key(open.category.id) {
    Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState(Int.MAX_VALUE)), verticalAlignment = Alignment.CenterVertically) {
        for (known in listOf(null) + open.line) {
            val name = known?.name ?: text(R.string.m_category_all)
            if (known != null) Icon(painterResource(R.drawable.ic_chevron_right), null, Modifier.size(18.dp), tint = MaterialTheme.colorScheme.outline)
            Box(
                Modifier.then(if (known == open) Modifier else Modifier.clickable(role = Role.Button) { onOpen(known) }).heightIn(min = 48.dp).padding(horizontal = 8.dp),
                Alignment.Center,
            ) {
                Text(name, maxLines = 1, style = MaterialTheme.typography.bodyLarge, color = if (known == open) Color.Unspecified else MaterialTheme.colorScheme.primary, fontWeight = if (known == open) FontWeight.Medium else null)
            }
        }
    }
}

/** The category whose level this is can be the answer too. */
@Composable
private fun ChooseOpen(open: Known, chosen: Boolean, onClick: () -> Unit) {
    Surface(onClick, Modifier.fillMaxWidth().current(chosen), shape = CardShape, color = MaterialTheme.colorScheme.primaryContainer, contentColor = MaterialTheme.colorScheme.onPrimaryContainer) {
        Row(Modifier.padding(horizontal = 16.dp, vertical = 12.dp), Arrangement.spacedBy(16.dp), Alignment.CenterVertically) {
            IconTile(open.look)
            Column(Modifier.weight(1f)) {
                Text(text(R.string.m_category_choose, "name" to open.name), style = MaterialTheme.typography.titleMedium)
                Text(text(R.string.m_category_exact), style = MaterialTheme.typography.bodyMedium)
            }
            if (chosen) Icon(painterResource(R.drawable.ic_check), null)
        }
    }
}

/** One of a level: opened when it has some under it, else chosen. [current], further down, says where it is. */
@Composable
private fun LevelRow(known: Known, set: Categories, current: Known?, onOpen: (Known) -> Unit, onPick: (String) -> Unit) {
    val count = set.under(known).size
    val line = current?.line.orEmpty()
    val below = if (known in line) line.drop(line.indexOf(known) + 1).map { it.name } else emptyList()
    CategoryRow(known, below, MaterialTheme.colorScheme.primary, known == current, count) { if (count > 0) onOpen(known) else onPick(known.category.id) }
}

/** One found by its name, chosen even with others under it: its parents tell it from another of the same name. */
@Composable
private fun FoundRow(known: Known, current: Known?, onClick: () -> Unit) =
    CategoryRow(known, known.line.dropLast(1).map { it.name }, MaterialTheme.colorScheme.onSurfaceVariant, known == current, 0, onClick)

@Composable
private fun CategoryRow(known: Known, place: List<String>, placeColor: Color, chosen: Boolean, count: Int, onClick: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().current(chosen).clickable(role = Role.Button, onClick = onClick).heightIn(min = 60.dp).padding(horizontal = 16.dp, vertical = 10.dp),
        Arrangement.spacedBy(12.dp), Alignment.CenterVertically,
    ) {
        IconTile(known.look)
        Column(Modifier.weight(1f).padding(start = 4.dp)) {
            Text(known.name, style = rowTitle, maxLines = if (largeText) 3 else 2, overflow = TextOverflow.Ellipsis)
            if (place.isNotEmpty()) Place(place, placeColor)
        }
        if (chosen) Icon(painterResource(R.drawable.ic_check), null, tint = MaterialTheme.colorScheme.primary)
        if (count > 0) Row(verticalAlignment = Alignment.CenterVertically) {
            val said = text(R.string.m_category_count, "count" to count)
            Text("$count", Modifier.semantics { contentDescription = said }, style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Chevron()
        }
    }
}

/** Said of the chosen one only: "not selected" on every other row would be in the way. */
private fun Modifier.current(chosen: Boolean) = if (chosen) semantics { selected = true } else this

@Composable
private fun NewRow(title: String, onClick: () -> Unit) = ListRow(
    title, titleColor = MaterialTheme.colorScheme.primary, onClick = onClick,
    leading = { Box(Modifier.size(40.dp), Alignment.Center) { Icon(painterResource(R.drawable.ic_add), null, tint = MaterialTheme.colorScheme.primary) } },
)

/** A path on the room there is: too long, it loses its middle ("Logement › … › Gaz"), never where it starts and ends. */
@Composable
private fun Place(names: List<String>, color: Color) {
    val style = MaterialTheme.typography.bodyMedium
    val lines = if (largeText) 2 else 1
    val measurer = rememberTextMeasurer()
    val full = names.joinToString(" › ")
    BoxWithConstraints(Modifier.clearAndSetSemantics { contentDescription = full }) {
        val width = constraints.maxWidth
        val shown = remember(names, width, style, lines) {
            val (first, last) = names.first() to names.last()
            val shorter = (names.size - 2 downTo 1).asSequence().map { "$first › … › ${names.takeLast(it).joinToString(" › ")}" }
            val cut = (first.length - 1 downTo 3).asSequence().map { "${first.take(it).trimEnd()}… › $last" }
            (sequenceOf(full) + shorter + if (names.size > 1) cut else emptySequence()).firstOrNull { !measurer.measure(it, style, maxLines = lines, constraints = Constraints(maxWidth = width)).hasVisualOverflow }
        }
        Text(shown ?: if (names.size > 1) "… › ${names.last()}" else full, color = color, style = style, maxLines = lines, overflow = TextOverflow.Ellipsis)
    }
}
