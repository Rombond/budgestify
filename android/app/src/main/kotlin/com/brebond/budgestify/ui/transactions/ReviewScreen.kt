package com.brebond.budgestify.ui.transactions

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.listSaver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.apis.LedgerApi.SignListTransactions
import com.brebond.budgestify.api.models.CategorisationRun
import com.brebond.budgestify.api.models.CategorisationRunGroup
import com.brebond.budgestify.api.models.CategorisationRunInput
import com.brebond.budgestify.api.models.CategoryKind
import com.brebond.budgestify.api.models.CategorySuggestionGroup
import com.brebond.budgestify.api.models.IgnoreMerchantsInput
import com.brebond.budgestify.api.models.IgnoreMerchantsInputMerchantsInner
import com.brebond.budgestify.session.Api
import com.brebond.budgestify.ui.Book
import com.brebond.budgestify.ui.NO_CATEGORY
import com.brebond.budgestify.ui.TRANSFER
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.components.ActionIcon
import com.brebond.budgestify.ui.components.Bar
import com.brebond.budgestify.ui.components.CategorySheet
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.IconTile
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.Message
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.SectionTitle
import com.brebond.budgestify.ui.components.SwitchRow
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.components.largeText
import com.brebond.budgestify.ui.components.moment
import com.brebond.budgestify.ui.components.rowTitle
import com.brebond.budgestify.ui.explanation
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import com.brebond.budgestify.ui.theme.LocalPalette
import java.time.LocalDate
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope

private val CategorySuggestionGroup.key get() = "$householdId/$merchantKey/$sign/$possibleTransfer"

/** One Merchant at a time: what it is, in one tap. */
@Composable
fun ReviewScreen() {
    val navigator = LocalNavigator.current
    val act = rememberAct()
    // Those put off until later, and how many are done: the progress is that of this visit.
    var later by rememberSaveable(stateSaver = listSaver<List<String>, String>({ it }, { it })) { mutableStateOf(emptyList()) }
    var done by rememberSaveable { mutableIntStateOf(0) }
    var always by rememberSaveable { mutableStateOf(false) }
    var choosing by rememberSaveable { mutableStateOf(false) }
    var history by rememberSaveable { mutableStateOf(false) }
    var restoring by rememberSaveable { mutableStateOf(false) }
    val data = load("review") { api ->
        coroutineScope {
            val lines = async { api.ledger.listTransactions(limit = 200).transactions }
            Review(api.rules.listCategorySuggestions().groups, lines.await().groupingBy { it.categoryId }.eachCount())
        }
    }
    val (ignored, groups) = data.state.value?.groups.orEmpty().partition { it.ignored }
    val group = groups.firstOrNull { it.key !in later }

    val file = { categoryId: String ->
        group!!
        act.startRun(then = { done++; always = false }, undone = { done-- }) { api ->
            // A run by Merchant never touches the lines that look like a Transfer: they are filed by name.
            if (group.possibleTransfer) CategorisationRunInput(CategorisationRunInput.Mode.LINES, householdId = group.householdId, transactionIds = api.lines(group), categoryId = categoryId)
            else CategorisationRunInput(
                CategorisationRunInput.Mode.GROUPS, householdId = group.householdId,
                groups = listOf(CategorisationRunGroup(group.merchantKey, CategorisationRunGroup.Sign.valueOf(group.sign.name), categoryId, createRule = always.takeIf { it })),
            )
        }
    }
    LoadedPage(text(R.string.review_title), data, actions = {
        if (ignored.isNotEmpty()) ActionIcon(R.drawable.ic_visibility_off, text(R.string.review_ignored_title, "count" to ignored.size)) { restoring = true }
        ActionIcon(R.drawable.ic_history, text(R.string.review_runs_open)) { history = true }
    }) {
        if (group == null) {
            block("none") {
                Message(R.drawable.ic_done_all, Hue.GREEN, text(R.string.m_review_done), text(if (later.isEmpty()) R.string.review_empty else R.string.m_review_later), if (later.isEmpty()) null else text(R.string.m_review_again), { later = emptyList() })
            }
            return@LoadedPage
        }
        val total = done + groups.size
        val at = done + groups.count { it.key in later } + 1
        block("progress") {
            Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Bar(at / total.toFloat(), MaterialTheme.colorScheme.primary)
                Text(text(R.string.m_review_progress, "at" to at, "total" to total), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        block("merchant") { Merchant(group) }
        if (group.possibleTransfer) block("transfer") {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Footnote(text(R.string.m_review_transfer))
                group.samples.firstOrNull()?.let { FilledTonalButton({ navigator.open(Route.TransactionDetail(it.id)) }, Modifier.fillMaxWidth().heightIn(min = 56.dp)) { Text(text(R.string.review_transfers_open)) } }
            }
        }
        block("choices") {
            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                SectionTitle(text(R.string.m_review_what))
                for (row in book.choices(group, data.state.value!!.uses).chunked(if (largeText) 1 else 2)) Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    for (known in row) Surface({ file(known.category.id) }, Modifier.weight(1f).heightIn(min = 64.dp), !act.busy, RoundedCornerShape(20.dp), LocalPalette.current.card) {
                        Row(Modifier.padding(12.dp), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
                            IconTile(known.look)
                            Text(known.name, style = MaterialTheme.typography.bodyLarge, maxLines = 2, overflow = TextOverflow.Ellipsis)
                        }
                    }
                }
                FilledTonalButton({ choosing = true }, Modifier.fillMaxWidth().heightIn(min = 56.dp)) { Text(text(R.string.m_review_other), style = MaterialTheme.typography.titleMedium) }
                if (!group.possibleTransfer) GroupCard { SwitchRow(text(R.string.m_review_always, "merchant" to group.merchant), always) { always = it } }
            }
        }
        block("later") {
            Row {
                TextButton({ later = later + group.key }, Modifier.weight(1f).heightIn(min = 48.dp)) { Text(text(R.string.m_review_notNow)) }
                TextButton({
                    act(R.string.m_review_ignored, undo = { it.ignore(group, false) }) { it.ignore(group, true) }
                }, Modifier.weight(1f).heightIn(min = 48.dp)) { Text(text(R.string.review_ignore)) }
            }
        }
    }
    if (choosing && group != null) {
        CategorySheet(group.householdId, null, { choosing = false }, (listOfNotNull(group.suggestion) + group.alternatives).map { it.categoryId }, income = group.sign == CategorySuggestionGroup.Sign.IN) { it?.let(file) }
    }
    if (history) RunsSheet { history = false }
    if (restoring && ignored.isNotEmpty()) ChoiceSheet(text(R.string.review_ignored_title, "count" to ignored.size), { restoring = false }) {
        Rows(ignored, inset = 16.dp) { one ->
            ListRow(one.merchant, subtitle = text(R.string.review_group_lines, "count" to one.count)) {
                val label = text(R.string.review_ignored_restoreLabel, "merchant" to one.merchant)
                TextButton({ if (ignored.size == 1) restoring = false; act { it.ignore(one, false) } }, Modifier.semantics { contentDescription = label }, !act.busy) { Text(text(R.string.review_ignored_restore)) }
            }
        }
        Footnote(text(R.string.review_ignored_hint))
    }
}

private suspend fun Api.ignore(group: CategorySuggestionGroup, ignored: Boolean) =
    rules.ignoreReviewMerchants(IgnoreMerchantsInput(ignored, listOf(IgnoreMerchantsInputMerchantsInner(group.merchantKey, IgnoreMerchantsInputMerchantsInner.Sign.valueOf(group.sign.name), group.householdId))))

/** The lines of a Merchant that wait for a category, as many as a run takes. */
private suspend fun Api.lines(group: CategorySuggestionGroup): List<String> {
    val ids = mutableListOf<String>()
    var cursor: String? = null
    do {
        val page = ledger.listTransactions(householdId = group.householdId, merchantKey = group.merchantKey, sign = SignListTransactions.valueOf(group.sign.name), uncategorised = true, cursor = cursor, limit = 200)
        // Without a Household the server lists every line, those of the others too.
        ids += page.transactions.filter { it.householdId == group.householdId }.map { it.id }
        cursor = page.nextCursor
    } while (cursor != null && ids.size < MOST_SELECTED)
    return ids.take(MOST_SELECTED)
}

/** [uses]: how many of the last lines each category has. */
private class Review(val groups: List<CategorySuggestionGroup>, val uses: Map<String?, Int>)

/** What the server suggests, filled up to four with the categories used most for this kind of line. */
private fun Book.choices(group: CategorySuggestionGroup, uses: Map<String?, Int>): List<com.brebond.budgestify.ui.Categories.Known> {
    val categories = categories(group.householdId)
    val kind = if (group.sign == CategorySuggestionGroup.Sign.IN) CategoryKind.INCOME else CategoryKind.EXPENSE
    val suggested = (listOfNotNull(group.suggestion) + group.alternatives).mapNotNull { categories[it.categoryId] }
    val (used, others) = categories.all.filter { it.category.kind == kind }.partition { it.category.id in uses }
    return (suggested + used.sortedByDescending { uses[it.category.id] } + others.filter { it.parent == null }).distinctBy { it.category.id }.take(4)
}

@Composable
private fun Merchant(group: CategorySuggestionGroup) {
    GroupCard {
        Column(Modifier.fillMaxWidth().padding(20.dp), Arrangement.spacedBy(6.dp), Alignment.CenterHorizontally) {
            IconTile(if (group.possibleTransfer) TRANSFER else NO_CATEGORY, 64.dp)
            Text(group.merchant, Modifier.padding(top = 8.dp), style = MaterialTheme.typography.titleLarge, textAlign = TextAlign.Center)
            val accounts = group.samples.mapNotNull { book.account(it.accountId)?.name }.distinct()
            Text(listOfNotNull(text(R.string.review_group_lines, "count" to group.count), accounts.singleOrNull()).joinToString(" · "), color = MaterialTheme.colorScheme.onSurfaceVariant)
            for (total in group.totals) Text(total.text(plus = true), style = MaterialTheme.typography.headlineSmall)
            HorizontalDivider(Modifier.padding(vertical = 8.dp), color = LocalPalette.current.separator)
            val samples = group.samples.take(4).map { "${shortDate(LocalDate.parse(it.date))} ${it.amount.text(plus = true)}" }
            Text(samples.joinToString("  ·  "), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center)
        }
    }
}

/** The last times several lines were filed or shared at once; each can be taken back. */
@Composable
fun RunsSheet(onClose: () -> Unit) {
    val act = rememberAct()
    val runs = load("runs") { it.rules.listCategorisationRuns() }.state
    ChoiceSheet(text(R.string.review_runs_title), onClose) {
        val all = runs.value
        when {
            all == null -> Footnote(text(runs.error?.explanation() ?: R.string.common_loading))
            all.isEmpty() -> Footnote(text(R.string.review_runs_empty))
            else -> {
                Rows(all, inset = 16.dp) { run -> Run(run, !act.busy) { act { act.undoRun(it, run.id) } } }
                Footnote(text(R.string.review_runs_hint))
            }
        }
    }
}

@Composable
private fun Run(run: CategorisationRun, enabled: Boolean, onUndo: () -> Unit) {
    val matched = run.kind == CategorisationRun.Kind.MATCH_PAST
    val title = when {
        matched -> R.string.review_runs_kind_matchPast
        run.kind == CategorisationRun.Kind.AUTO -> R.string.review_runs_kind_auto
        run.mode == CategorisationRun.Mode.GROUPS -> R.string.review_runs_mode_groups
        run.mode == CategorisationRun.Mode.SHARE -> R.string.review_runs_mode_share
        run.mode == CategorisationRun.Mode.RULES -> R.string.review_runs_mode_rules
        run.mode == CategorisationRun.Mode.SUGGESTIONS -> R.string.review_runs_mode_suggestions
        else -> R.string.review_runs_mode_lines
    }
    Row(Modifier.padding(start = 16.dp, end = 8.dp, top = 10.dp, bottom = 10.dp).heightIn(min = 48.dp), Arrangement.spacedBy(8.dp), Alignment.CenterVertically) {
        Column(Modifier.weight(1f).semantics(mergeDescendants = true) {}) {
            Text(text(title), style = rowTitle)
            val facts = listOfNotNull(text(R.string.review_group_lines, "count" to if (matched) run.settled else run.categorised), moment(run.createdAt), if (run.undoneAt != null) text(R.string.review_runs_undone) else null)
            Text(facts.joinToString(" · "), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        if (run.undoneAt == null) TextButton(onUndo, Modifier.heightIn(min = 48.dp), enabled) { Text(text(R.string.review_undo)) }
    }
}
