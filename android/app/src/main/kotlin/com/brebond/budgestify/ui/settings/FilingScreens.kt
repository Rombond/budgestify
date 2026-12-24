package com.brebond.budgestify.ui.settings

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.CategorisationRule
import com.brebond.budgestify.api.models.CategorisationRuleInput
import com.brebond.budgestify.api.models.CategorisationRuleOrder
import com.brebond.budgestify.api.models.CategorisationRulePreviewInput
import com.brebond.budgestify.api.models.CategorisationSettings
import com.brebond.budgestify.api.models.CategorisationSettingsInput
import com.brebond.budgestify.api.models.CategoryInput
import com.brebond.budgestify.api.models.CategoryKind
import com.brebond.budgestify.api.models.RuleSign
import com.brebond.budgestify.api.models.SuggestedRule
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.ui.Categories
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.budget.Chosen
import com.brebond.budgestify.ui.byName
import com.brebond.budgestify.ui.categoryName
import com.brebond.budgestify.ui.components.AccountSheet
import com.brebond.budgestify.ui.components.ActionIcon
import com.brebond.budgestify.ui.components.CategorySheet
import com.brebond.budgestify.ui.components.Choice
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.Confirm
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.FormPage
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.GroupTitle
import com.brebond.budgestify.ui.components.IconTile
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.MenuTile
import com.brebond.budgestify.ui.components.Message
import com.brebond.budgestify.ui.components.PickRow
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.SwitchRow
import com.brebond.budgestify.ui.components.TextDialog
import com.brebond.budgestify.ui.components.TransactionRow
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.explanation
import com.brebond.budgestify.ui.keeping
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.rememberChanged
import com.brebond.budgestify.ui.rememberTyped
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import com.brebond.budgestify.ui.transactions.DangerButton
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import java.time.LocalDate
import kotlinx.coroutines.delay

/** The User's own things, or a Household's. Nothing to choose without a Household. */
@Composable
private fun Scope(householdId: String?, onPick: (String?) -> Unit) {
    val homes = book.homes
    if (homes.isNotEmpty()) Choice(listOf(null to text(R.string.balances_you)) + homes.map { it.id to it.name }, householdId, onSelect = onPick)
}

private enum class Editing { ADD, RENAME, PARENT, DELETE }

@Composable
fun CategoriesScreen() {
    val context = LocalContext.current
    val act = rememberAct()
    var householdId by rememberSaveable { mutableStateOf<String?>(null) }
    var kind by rememberSaveable { mutableStateOf(CategoryKind.EXPENSE) }
    var opened by rememberSaveable { mutableStateOf<String?>(null) }
    var editing by rememberSaveable { mutableStateOf<Editing?>(null) }
    // The categories are in the book already; what the page waits for is the book itself.
    val data = load("categories/$householdId") { it.ledger.listCategories(householdId) }
    LoadedPage(text(R.string.categories_title), data, actions = { ActionIcon(R.drawable.ic_add, text(R.string.categories_add)) { opened = null; editing = Editing.ADD } }, choices = {
        block("scope") {
            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Scope(householdId) { householdId = it }
                Choice(listOf(CategoryKind.EXPENSE to text(R.string.reports_section_expense), CategoryKind.INCOME to text(R.string.reports_section_income)), kind) { kind = it }
            }
        }
    }) { tree ->
        val known = Categories(tree, context::categoryName)
        for (top in known.all.filter { it.parent == null && it.category.kind == kind }) block(top.category.id) {
            // Under each other as they are in the tree; one deeper than the second level says where it is.
            Rows(known.all.filter { it.root === top }) { item ->
                ListRow(item.name, subtitle = item.parent?.takeIf { it.parent != null }?.path, leading = { IconTile(item.look) }, chevron = true, onClick = { opened = item.category.id })
            }
        }
    }
    val known = data.state.value?.let { Categories(it, context::categoryName) } ?: return
    val item = known[opened]
    val close = { editing = null; opened = null }
    val change = { name: String, parentId: String? -> act(R.string.categories_saved) { it.ledger.updateCategory(item!!.category.id, CategoryInput(name, householdId, parentId)) } }
    when (editing) {
        null -> if (item != null) ChoiceSheet(item.name, close) {
            GroupCard {
                ListRow(text(R.string.m_scenario_rename), onClick = { editing = Editing.RENAME })
                RowDivider()
                ListRow(text(R.string.m_category_move), subtitle = known[item.category.parentId]?.name ?: text(R.string.categories_topLevel), chevron = true, onClick = { editing = Editing.PARENT })
                RowDivider()
                ListRow(text(R.string.categories_addUnder, "name" to item.name), onClick = { editing = Editing.ADD })
            }
            DangerButton(text(R.string.categories_delete)) { editing = Editing.DELETE }
        }
        Editing.ADD -> TextDialog(if (item == null) text(R.string.categories_add) else text(R.string.categories_addUnder, "name" to item.name), "", close, R.string.categories_saved, empty = false) { api, name ->
            api.ledger.createCategory(CategoryInput(name, householdId, item?.category?.id, if (item == null) kind else null))
        }
        Editing.RENAME -> TextDialog(text(R.string.m_scenario_rename), item?.name.orEmpty(), close, R.string.categories_saved, empty = false) { api, name -> api.ledger.updateCategory(item!!.category.id, CategoryInput(name, householdId, item.category.parentId)) }
        Editing.PARENT -> if (item != null) ChoiceSheet(text(R.string.m_category_move), close) {
            val places = known.all.filter { it.category.kind == item.category.kind && item !in it.line }
            GroupCard { ListRow(text(R.string.categories_topLevel), onClick = { change(item.category.name, null); close() }) { Chosen(item.category.parentId == null) } }
            Rows(places) { place -> ListRow(place.path, leading = { IconTile(place.look) }, onClick = { change(item.category.name, place.category.id); close() }) { Chosen(item.category.parentId == place.category.id) } }
        }
        Editing.DELETE -> if (item != null) {
            val usage = load("usage/${item.category.id}") { it.ledger.getCategoryUsage(item.category.id) }.state.value
            val body = when {
                item.category.children.isNotEmpty() -> text(R.string.categories_hasChildren)
                usage == null -> text(R.string.common_loading)
                else -> listOfNotNull(
                    text(R.string.categories_usage_transactions, "count" to usage.transactions),
                    if (usage.recurringCharges > 0) text(R.string.categories_usage_charges, "count" to usage.recurringCharges) else null,
                    if (usage.rules > 0) text(R.string.categories_usage_rules, "count" to usage.rules) else null,
                    if (usage.capped) text(R.string.categories_usage_capped) else null,
                ).joinToString("\n")
            }
            if (item.category.children.isNotEmpty()) Confirm(item.name, body, text(R.string.m_form_close), close) {}
            else Confirm(text(R.string.categories_confirmDelete, "name" to item.name), body, text(R.string.categories_delete), close) { act(R.string.categories_deleted) { it.ledger.deleteCategory(item.category.id) } }
        }
    }
}

private class Filing(val rules: List<CategorisationRule>, val auto: CategorisationSettings.AutoApply, val suggested: List<SuggestedRule>)

@Composable
fun RulesScreen() {
    val navigator = LocalNavigator.current
    val act = rememberAct()
    var householdId by rememberSaveable { mutableStateOf<String?>(null) }
    var surer by rememberSaveable { mutableStateOf(false) }
    var sorting by rememberSaveable { mutableStateOf(false) }
    val data = load("rules/$householdId") { api ->
        coroutineScope {
            val rules = async { api.rules.listCategorisationRules(householdId) }
            val auto = async { api.rules.getCategorisationSettings(householdId).autoApply }
            // Asked for the User's own, the server adds those of their Households: each is shown, and sorted, with its owner.
            Filing(rules.await().filter { it.householdId == householdId }, auto.await(), api.rules.listSuggestedRules(householdId).filter { it.householdId == householdId })
        }
    }
    val setAuto = { mode: CategorisationSettingsInput.AutoApply -> act(R.string.rules_auto_saved) { it.rules.setCategorisationSettings(CategorisationSettingsInput(mode), householdId) } }
    LoadedPage(text(R.string.m_rules_title), data, actions = { ActionIcon(R.drawable.ic_add, text(R.string.rules_new)) { navigator.open(Route.EditRule(householdId = householdId)) } }, choices = {
        block("scope") { Scope(householdId) { householdId = it } }
    }) { filing ->
        block("auto") {
            GroupCard {
                val on = filing.auto != CategorisationSettings.AutoApply.OFF
                SwitchRow(text(R.string.m_rules_auto), on, enabled = !act.busy, subtitle = text(R.string.m_rules_autoHint), leading = { MenuTile(R.drawable.ic_auto_awesome, Hue.VIOLET) }) { setAuto(if (it) CategorisationSettingsInput.AutoApply.HIGH else CategorisationSettingsInput.AutoApply.OFF) }
                if (on) {
                    RowDivider()
                    PickRow(text(R.string.m_rules_when), text(if (filing.auto == CategorisationSettings.AutoApply.ALL) R.string.rules_auto_mode_all else R.string.m_rules_sure)) { surer = true }
                }
            }
        }
        if (filing.suggested.isNotEmpty()) block("suggested") {
            Column {
                GroupTitle(text(R.string.rules_suggested_title))
                Rows(filing.suggested) { rule ->
                    ListRow(rule.merchant, subtitle = text(R.string.m_rules_goes, "category" to (book.category(rule.categoryId)?.name ?: "?")), leading = { IconTile(book.look(rule.categoryId)) }) {
                        TextButton({
                            act(R.string.rules_created) { it.rules.createCategorisationRule(CategorisationRuleInput(rule.merchant, rule.categoryId, rule.householdId, merchantKey = rule.merchantKey, sign = RuleSign.valueOf(rule.sign.name))) }
                        }, enabled = !act.busy) { Text(text(R.string.categories_create)) }
                    }
                }
            }
        }
        block("rules") {
            Column {
                GroupTitle(text(R.string.m_rules_yours))
                if (filing.rules.isEmpty()) Footnote(text(R.string.rules_empty))
                else Rows(filing.rules) { rule ->
                    ListRow(rule.name, subtitle = text(R.string.m_rules_goes, "category" to (book.category(rule.categoryId)?.name ?: "?")), leading = { IconTile(book.look(rule.categoryId)) }, chevron = true, onClick = { navigator.open(Route.EditRule(rule.id, householdId)) })
                }
                Footnote(text(R.string.m_rules_how))
            }
        }
        if (filing.rules.isNotEmpty()) block("more") {
            GroupCard {
                if (filing.rules.size > 1) {
                    ListRow(text(R.string.m_rules_sort), chevron = true, onClick = { sorting = true })
                    RowDivider()
                }
                ListRow(text(R.string.rules_apply), onClick = { act(R.string.m_rules_applied) { it.rules.applyCategorisationRules() } })
            }
        }
    }
    val filing = data.state.value ?: return
    if (surer) ChoiceSheet(text(R.string.m_rules_when), { surer = false }) {
        GroupCard {
            ListRow(text(R.string.rules_auto_mode_high), onClick = { surer = false; setAuto(CategorisationSettingsInput.AutoApply.HIGH) }) { Chosen(filing.auto == CategorisationSettings.AutoApply.HIGH) }
            RowDivider()
            ListRow(text(R.string.rules_auto_mode_all), onClick = { surer = false; setAuto(CategorisationSettingsInput.AutoApply.ALL) }) { Chosen(filing.auto == CategorisationSettings.AutoApply.ALL) }
        }
    }
    if (sorting) ChoiceSheet(text(R.string.m_rules_sort), { sorting = false }) {
        Footnote(text(R.string.m_rules_sortHint))
        val move = { from: Int, to: Int ->
            val ids = filing.rules.map { it.id }.toMutableList().apply { add(to, removeAt(from)) }
            act { it.rules.reorderCategorisationRules(CategorisationRuleOrder(ids, householdId)) }
        }
        Rows(filing.rules, inset = 16.dp) { rule ->
            val index = filing.rules.indexOf(rule)
            ListRow(rule.name) {
                Row {
                    if (index > 0) ActionIcon(R.drawable.ic_arrow_upward, "${text(R.string.rules_moveUp)} ${rule.name}") { move(index, index - 1) }
                    if (index < filing.rules.lastIndex) ActionIcon(R.drawable.ic_arrow_downward, "${text(R.string.rules_moveDown)} ${rule.name}") { move(index, index + 1) }
                }
            }
        }
    }
}

private enum class Part { CATEGORY, ACCOUNT, SHARE }

@Composable
fun EditRuleScreen(route: Route.EditRule) {
    val loaded = load("rule/$route") { api -> listOf(route.id?.let { id -> api.rules.listCategorisationRules(route.householdId).firstOrNull { it.id == id } }) }.state
    if (loaded.value != null && LocalBook.current.state.value != null) return RuleForm(route, loaded.value.first())
    FormPage(text(R.string.rules_edit), text(R.string.common_save), {}, enabled = false, busy = loaded.loading, dirty = false) { loaded.error?.let { Footnote(text(it.explanation())) } }
}

@Composable
private fun RuleForm(route: Route.EditRule, rule: CategorisationRule?) {
    val known = book
    val navigator = LocalNavigator.current
    val act = rememberAct()
    var name by rememberTyped("name") { mutableStateOf(rule?.name.orEmpty()) }
    var contains by rememberTyped("contains") { mutableStateOf(rule?.contains.orEmpty()) }
    var startsWith by rememberTyped("startsWith") { mutableStateOf(rule?.startsWith.orEmpty()) }
    var categoryId by rememberTyped("categoryId") { mutableStateOf(rule?.categoryId) }
    var accountId by rememberTyped("accountId") { mutableStateOf(rule?.accountId) }
    var shareWith by rememberTyped("shareWith") { mutableStateOf(rule?.shareWithHouseholdId) }
    var sign by rememberTyped("sign") { mutableStateOf(rule?.sign ?: RuleSign.ANY) }
    var picking by rememberTyped("picking") { mutableStateOf<Part?>(null) }
    var deleting by rememberTyped("deleting") { mutableStateOf(false) }
    val householdId = rule?.householdId ?: route.householdId
    val condition = contains.isNotBlank() || startsWith.isNotBlank() || rule?.merchantKey != null || accountId != null || rule?.amountMin != null || rule?.amountMax != null
    val save = {
        // What this form does not show (Merchant, amounts, charge) stays as it was.
        val input = CategorisationRuleInput(
            name.trim().ifEmpty { contains.trim().ifEmpty { startsWith.trim() } }, categoryId!!, householdId, contains.trim().ifEmpty { null }, startsWith.trim().ifEmpty { null }, rule?.merchantKey, accountId, sign,
            rule?.amountMin, rule?.amountMax, shareWith, rule?.chargeId.takeIf { shareWith == null },
        )
        act(if (rule == null) R.string.rules_created else R.string.rules_saved, then = navigator.closing()) { if (rule == null) it.rules.createCategorisationRule(input) else it.rules.updateCategorisationRule(rule.id, input) }
    }
    val dirty = rememberChanged(name, contains, startsWith, categoryId, accountId, shareWith, sign)
    FormPage(text(if (rule == null) R.string.rules_new else R.string.rules_edit), text(R.string.common_save), save, condition && categoryId != null && (name + contains + startsWith).isNotBlank(), act.busy, dirty) {
        GroupTitle(text(R.string.rules_conditions))
        if (rule?.merchantKey != null) GroupCard { ListRow(text(R.string.rules_field_merchant), subtitle = rule.merchantKey) }
        Words(contains, R.string.rules_field_contains) { contains = it }
        Words(startsWith, R.string.rules_field_startsWith) { startsWith = it }
        Choice(listOf(RuleSign.ANY to text(R.string.rules_sign_any), RuleSign.OUT to text(R.string.m_flow_out), RuleSign.IN to text(R.string.m_flow_in)), sign) { sign = it }
        GroupCard {
            PickRow(text(R.string.rules_field_account), book.account(accountId)?.name ?: text(R.string.rules_anyAccount)) { picking = Part.ACCOUNT }
            val amounts = listOfNotNull(rule?.amountMin?.let { text(R.string.rules_summary_min, "amount" to it.text()) }, rule?.amountMax?.let { text(R.string.rules_summary_max, "amount" to it.text()) })
            if (amounts.isNotEmpty()) {
                RowDivider()
                ListRow(text(R.string.tx_field_amount), subtitle = amounts.joinToString(" · "))
            }
        }
        if (condition) Matching(CategorisationRulePreviewInput(householdId, contains.trim().ifEmpty { null }, startsWith.trim().ifEmpty { null }, rule?.merchantKey, accountId, sign, rule?.amountMin, rule?.amountMax))
        GroupTitle(text(R.string.rules_action))
        GroupCard {
            PickRow(text(R.string.tx_field_category), book.category(categoryId)?.path ?: text(R.string.m_op_choose)) { picking = Part.CATEGORY }
            if (householdId == null && book.shareable(shareWith).isNotEmpty()) {
                RowDivider()
                PickRow(text(R.string.rules_field_share), book.household(shareWith)?.name ?: text(R.string.rules_share_no)) { picking = Part.SHARE }
            }
        }
        Words(name, R.string.rules_field_name) { name = it }
        if (rule != null) DangerButton(text(R.string.rules_delete)) { deleting = true }
    }
    val close = { picking = null }
    when (picking) {
        Part.CATEGORY -> CategorySheet(shareWith ?: householdId, categoryId, close, income = sign == RuleSign.IN) { categoryId = it }
        Part.ACCOUNT -> AccountSheet(book.openAccounts.filter { it.householdId == householdId }, accountId, close, all = text(R.string.rules_anyAccount)) { accountId = it?.id }
        Part.SHARE -> ChoiceSheet(text(R.string.rules_field_share), close) {
            Rows(listOf(null) + book.shareable(shareWith), inset = 16.dp) { home -> ListRow(home?.name ?: text(R.string.rules_share_no), onClick = { shareWith = home?.id; categoryId = known.sameCategory(categoryId, shareWith ?: householdId); close() }) { Chosen(shareWith == home?.id) } }
        }
        null -> {}
    }
    if (deleting && rule != null) Confirm(rule.name, text(R.string.rules_confirmDelete), text(R.string.rules_delete), { deleting = false }) { act(R.string.rules_deleted, then = navigator.closing()) { it.rules.deleteCategorisationRule(rule.id) } }
}

/** How many lines a rule would catch, asked once the typing pauses: the server answers 30 times a minute. */
@Composable
private fun Matching(conditions: CategorisationRulePreviewInput) {
    var asked by remember { mutableStateOf(conditions) }
    LaunchedEffect(conditions) {
        delay(600)
        asked = conditions
    }
    val found = load("rule-preview/$asked") { it.rules.previewCategorisationRule(asked) }.keeping().state.takeIf { it.error == null }?.value ?: return
    val left = if (found.matches == 0) null else text(R.string.rules_preview_uncategorised, "count" to found.uncategorised)
    Footnote(listOfNotNull(text(R.string.rules_preview_matches, "count" to found.matches), left?.replaceFirstChar { it.titlecase(locale()) }?.plus("."), if (found.truncated == true) text(R.string.rules_preview_truncated) else null).joinToString(" "))
}

@Composable
private fun Words(value: String, label: Int, onChange: (String) -> Unit) =
    OutlinedTextField(value, { onChange(it.take(100)) }, Modifier.fillMaxWidth(), label = { Text(text(label)) }, singleLine = true, shape = RoundedCornerShape(16.dp), keyboardOptions = KeyboardOptions(KeyboardCapitalization.Sentences))

private val TAG_HUES = listOf(Hue.PINK, Hue.BLUE, Hue.TEAL, Hue.SLATE, Hue.ORANGE, Hue.VIOLET)

@Composable
fun TagsScreen() {
    val navigator = LocalNavigator.current
    val data = load("tags") { api -> coroutineScope { (listOf(null) + api.ledger.listHouseholds().map { it.id }).map { async { api.ledger.listTags(it) } }.awaitAll().flatten().distinct().byName { it } } }
    LoadedPage(text(R.string.m_tags_title), data) { tags ->
        if (tags.isEmpty()) block("none") { Message(R.drawable.ic_sell, Hue.TEAL, text(R.string.m_tags_none), text(R.string.m_tags_how)) }
        else block("tags") {
            Column {
                Rows(tags, inset = 64.dp) { tag -> ListRow("#$tag", leading = { MenuTile(R.drawable.ic_sell, TAG_HUES[tags.indexOf(tag) % TAG_HUES.size]) }, chevron = true, onClick = { navigator.open(Route.TagLines(tag)) }) }
                Footnote(text(R.string.m_tags_how))
            }
        }
    }
}

/** The lines that carry a tag, whatever their category, and what they come to. */
@Composable
fun TagLinesScreen(tag: String) {
    val navigator = LocalNavigator.current
    val data = load("tag/$tag") { it.ledger.listTransactions(tag = tag, limit = 200) }
    LoadedPage("#$tag", data) { page ->
        block("total") {
            // Only when everything is there: a sum of the first lines would be wrong.
            val totals = if (page.nextCursor != null) emptyList() else page.transactions.groupBy { it.amount.currency }.values.map { lines -> lines.map { it.amount }.reduce(Money::plus) }
            Column {
                for (total in totals) Text(total.text(plus = true), style = MaterialTheme.typography.displaySmall)
                Text(text(R.string.review_group_lines, "count" to page.transactions.size) + if (page.nextCursor != null) "+" else "", color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        block("lines") { if (page.transactions.isNotEmpty()) Rows(page.transactions) { line -> TransactionRow(line, about = "${shortDate(LocalDate.parse(line.date))} · ${book.category(line.categoryId)?.name ?: text(R.string.tx_noCategory)}") { navigator.open(Route.TransactionDetail(line.id)) } } }
    }
}
