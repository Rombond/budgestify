package com.brebond.budgestify.ui.settings

import android.icu.text.ListFormatter
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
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
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.CategorisationRule
import com.brebond.budgestify.api.models.CategorisationRuleInput
import com.brebond.budgestify.api.models.CategorisationRuleOrder
import com.brebond.budgestify.api.models.CategorisationRulePreviewInput
import com.brebond.budgestify.api.models.CategorisationRuleResult
import com.brebond.budgestify.api.models.CategorisationSettings
import com.brebond.budgestify.api.models.CategorisationSettingsInput
import com.brebond.budgestify.api.models.CategoryInput
import com.brebond.budgestify.api.models.CategoryKind
import com.brebond.budgestify.api.models.RecurringCharge
import com.brebond.budgestify.api.models.RuleSign
import com.brebond.budgestify.api.models.SubcategoryAnswer
import com.brebond.budgestify.api.models.SubcategorySuggestion
import com.brebond.budgestify.api.models.SuggestedRule
import com.brebond.budgestify.api.models.Transaction
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.session.Api
import com.brebond.budgestify.ui.Act
import com.brebond.budgestify.ui.Categories
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.budget.Chosen
import com.brebond.budgestify.ui.byName
import com.brebond.budgestify.ui.categoryName
import com.brebond.budgestify.ui.components.AccountSheet
import com.brebond.budgestify.ui.components.ActionIcon
import com.brebond.budgestify.ui.components.Amount
import com.brebond.budgestify.ui.components.CategorySheet
import com.brebond.budgestify.ui.components.Choice
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.Confirm
import com.brebond.budgestify.ui.components.CurrencySheet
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
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.components.title
import com.brebond.budgestify.ui.decimalSeparator
import com.brebond.budgestify.ui.explanation
import com.brebond.budgestify.ui.keeping
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.rememberChanged
import com.brebond.budgestify.ui.rememberTyped
import com.brebond.budgestify.ui.seedName
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import com.brebond.budgestify.ui.transactions.DangerButton
import com.brebond.budgestify.ui.transactions.Filters
import java.io.IOException
import java.time.LocalDate
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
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
    // Kinds of spending the server found inside a category: without them the page is still whole. Asked for the User's own, it adds those of their Households.
    val proposed = load("subcategories/$householdId") { api -> api.rules.listSubcategorySuggestions(householdId).filter { it.householdId == householdId } }.state.value
    LoadedPage(text(R.string.categories_title), data, actions = { ActionIcon(R.drawable.ic_add, text(R.string.categories_add)) { opened = null; editing = Editing.ADD } }, choices = {
        block("scope") {
            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Scope(householdId) { householdId = it }
                Choice(listOf(CategoryKind.EXPENSE to text(R.string.reports_section_expense), CategoryKind.INCOME to text(R.string.reports_section_income)), kind) { kind = it }
            }
        }
    }) { tree ->
        val known = Categories(tree, context::categoryName)
        if (kind == CategoryKind.EXPENSE && !proposed.isNullOrEmpty()) block("proposed") {
            Column {
                GroupTitle(text(R.string.review_sub_title))
                Column(verticalArrangement = Arrangement.spacedBy(12.dp)) { for (found in proposed) Proposed(found, known, act) }
                Footnote(text(R.string.review_sub_hint))
            }
        }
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
            val asked = load("usage/${item.category.id}") { it.ledger.getCategoryUsage(item.category.id) }.state
            val usage = asked.value
            val body = when {
                item.category.children.isNotEmpty() -> text(R.string.categories_hasChildren)
                usage == null -> text(asked.error?.explanation() ?: R.string.common_loading)
                else -> listOfNotNull(
                    text(R.string.categories_usage_transactions, "count" to usage.transactions),
                    if (usage.recurringCharges > 0) text(R.string.categories_usage_charges, "count" to usage.recurringCharges) else null,
                    if (usage.rules > 0) text(R.string.categories_usage_rules, "count" to usage.rules) else null,
                    if (usage.capped) text(R.string.categories_usage_capped) else null,
                ).joinToString("\n")
            }
            if (item.category.children.isNotEmpty()) Confirm(item.name, body, text(R.string.m_form_close), close) {}
            else Confirm(text(R.string.categories_confirmDelete, "name" to item.name), body, text(R.string.categories_delete), close, enabled = usage != null) { act(R.string.categories_deleted) { it.ledger.deleteCategory(item.category.id) } }
        }
    }
}

/** A subcategory the server proposes: nothing is made before it is accepted. */
@Composable
private fun Proposed(found: SubcategorySuggestion, known: Categories, act: Act) {
    val name = LocalContext.current.seedName(found.key, found.name)
    val answer = { accept: Boolean -> act(if (accept) R.string.categories_saved else null) { it.rules.answerSubcategorySuggestion(SubcategoryAnswer(found.key, accept, found.householdId)) } }
    GroupCard {
        ListRow(name, subtitle = listOfNotNull(known[found.parentId]?.name, text(R.string.review_group_lines, "count" to found.count)).joinToString(" · "), leading = { IconTile(known.look(found.parentId)) })
        Column(Modifier.padding(start = 16.dp, end = 16.dp, bottom = 16.dp), Arrangement.spacedBy(12.dp)) {
            if (found.merchants.isNotEmpty()) Text(ListFormatter.getInstance(locale()).format(found.merchants), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            val (create, decline) = text(R.string.review_sub_createLabel, "name" to name) to text(R.string.review_sub_declineLabel, "name" to name)
            FlowRow(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Button({ answer(true) }, Modifier.heightIn(min = 48.dp).semantics { contentDescription = create }, !act.busy) { Text(text(R.string.review_sub_create)) }
                TextButton({ answer(false) }, Modifier.heightIn(min = 48.dp).semantics { contentDescription = decline }, !act.busy) { Text(text(R.string.review_sub_decline)) }
            }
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
            val suggested = async {
                try {
                    api.rules.listSuggestedRules(householdId)
                } catch (_: IOException) {
                    emptyList() // the page is complete without them
                }
            }
            // Asked for the User's own, the server adds those of their Households: each is shown, and sorted, with its owner.
            Filing(rules.await().filter { it.householdId == householdId }, auto.await(), suggested.await().filter { it.householdId == householdId })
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
                    Column {
                        ListRow(rule.merchant, leading = { IconTile(book.look(rule.categoryId)) }) {
                            TextButton({
                                act(R.string.rules_created) { it.rules.createCategorisationRule(CategorisationRuleInput(rule.merchant, rule.categoryId, rule.householdId, merchantKey = rule.merchantKey, sign = RuleSign.valueOf(rule.sign.name))) }
                            }, enabled = !act.busy) { Text(text(R.string.categories_create)) }
                        }
                        // Under the row, whole: it is the reason to say yes.
                        val why = text(R.string.rules_suggested_detail, "count" to rule.count, "percent" to rule.agreement, "category" to (book.category(rule.categoryId)?.name ?: "?"))
                        val waiting = if (rule.uncategorised > 0) text(R.string.rules_suggested_waiting, "count" to rule.uncategorised) else null
                        Text(listOfNotNull(why, waiting).joinToString(" · "), Modifier.padding(start = 72.dp, end = 16.dp, bottom = 12.dp), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
                Footnote(text(R.string.rules_suggested_hint))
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
                ListRow(text(R.string.rules_apply), onClick = { act.applyRules() })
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

/** Files what has no category, says how much was, and can take it back. */
private fun Act.applyRules() {
    var result: CategorisationRuleResult? = null
    invoke(then = {
        result?.run {
            val undo: (suspend (Api) -> Unit)? = runId?.let { id -> { it.rules.undoCategorisationRun(id) } }
            if (settled > 0) say(R.string.m_rules_appliedSettled, "count" to categorised, "settled" to settled, undo = undo)
            else say(R.string.rules_applied, "count" to categorised, undo = undo)
        }
    }) { result = it.rules.applyCategorisationRules() }
}

private enum class Part { CATEGORY, ACCOUNT, CURRENCY, SHARE, CHARGE }

/** What the form starts from: the [rule] to change, or the [line] a new one is made from. */
private class Start(val rule: CategorisationRule?, val line: Transaction?, val charges: List<RecurringCharge>)

@Composable
fun EditRuleScreen(route: Route.EditRule) {
    val loaded = load("rule/$route") { api ->
        coroutineScope {
            val line = async { route.transactionId?.let { api.ledger.getTransaction(it) } }
            // The archived ones too: a rule may still name one.
            val charges = async { api.recurring.listRecurringCharges(includeArchived = true) }
            Start(route.id?.let { id -> api.rules.listCategorisationRules(route.householdId).firstOrNull { it.id == id } }, line.await(), charges.await())
        }
    }.state
    if (loaded.value != null && LocalBook.current.state.value != null) return RuleForm(route, loaded.value)
    FormPage(text(if (route.id == null) R.string.rules_new else R.string.rules_edit), text(R.string.common_save), {}, enabled = false, busy = loaded.loading, dirty = false) { loaded.error?.let { Footnote(text(it.explanation())) } }
}

@Composable
private fun RuleForm(route: Route.EditRule, start: Start) {
    val known = book
    val rule = start.rule
    val line = start.line
    val navigator = LocalNavigator.current
    val act = rememberAct()
    val decimal = decimalSeparator(locale())
    val householdId = rule?.householdId ?: line?.householdId ?: route.householdId
    var name by rememberTyped("name") { mutableStateOf(rule?.name ?: line?.let { it.merchant ?: it.description }.orEmpty()) }
    // The Merchant holds however the bank writes it.
    var merchant by rememberTyped("merchant") { mutableStateOf(rule?.merchantKey ?: route.merchantKey ?: line?.merchantKey.orEmpty()) }
    var contains by rememberTyped("contains") { mutableStateOf(rule?.contains ?: line?.description?.takeIf { merchant.isEmpty() }.orEmpty()) }
    var startsWith by rememberTyped("startsWith") { mutableStateOf(rule?.startsWith.orEmpty()) }
    var categoryId by rememberTyped("categoryId") { mutableStateOf(rule?.categoryId ?: line?.categoryId) }
    var accountId by rememberTyped("accountId") { mutableStateOf(rule?.accountId) }
    var min by rememberTyped("min") { mutableStateOf(rule?.amountMin?.input(decimal).orEmpty()) }
    var max by rememberTyped("max") { mutableStateOf(rule?.amountMax?.input(decimal).orEmpty()) }
    var currency by rememberTyped("currency") {
        mutableStateOf((rule?.amountMin ?: rule?.amountMax ?: line?.amount)?.currency ?: known.household(householdId)?.referenceCurrency ?: known.me.currency ?: known.accounts.firstOrNull()?.currency ?: "CAD")
    }
    var shareWith by rememberTyped("shareWith") { mutableStateOf(rule?.shareWithHouseholdId) }
    var chargeId by rememberTyped("chargeId") { mutableStateOf(rule?.chargeId) }
    var sign by rememberTyped("sign") { mutableStateOf(rule?.sign ?: if (line == null) RuleSign.ANY else if (line.amount.isNegative) RuleSign.OUT else RuleSign.IN) }
    var more by rememberTyped("more") { mutableStateOf(rule != null && (rule.startsWith != null || rule.accountId != null || rule.amountMin != null || rule.amountMax != null)) }
    var picking by rememberTyped("picking") { mutableStateOf<Part?>(null) }
    var deleting by rememberTyped("deleting") { mutableStateOf(false) }

    val least = Money.parse(min, currency, decimal)
    val most = Money.parse(max, currency, decimal)
    val amounts = (least != null || min.isBlank()) && (most != null || max.isBlank()) && least?.isNegative != true && most?.isNegative != true && (least == null || most == null || least.minor <= most.minor)
    val conditions = CategorisationRulePreviewInput(householdId, contains.typed(), startsWith.typed(), merchant.typed(), accountId, sign, least, most)
    // The direction alone is not a condition.
    val ready = amounts && conditions.run { contains ?: startsWith ?: merchantKey ?: this.accountId ?: amountMin ?: amountMax } != null
    val save = {
        val called = name.typed() ?: conditions.merchantKey ?: conditions.contains ?: conditions.startsWith ?: known.account(accountId)?.name ?: known.category(categoryId)?.name.orEmpty()
        val input = CategorisationRuleInput(
            called, categoryId!!, householdId, conditions.contains, conditions.startsWith, conditions.merchantKey, accountId, sign, least, most, shareWith, chargeId.takeIf { shareWith == null },
        )
        act(if (rule == null) R.string.rules_created else R.string.rules_saved, then = navigator.closing()) { if (rule == null) it.rules.createCategorisationRule(input) else it.rules.updateCategorisationRule(rule.id, input) }
    }
    val dirty = rememberChanged(name, merchant, contains, startsWith, categoryId, accountId, min, max, currency, shareWith, chargeId, sign)
    val charges = start.charges.filter { it.id == chargeId || !it.archived && it.householdId.takeIf { _ -> it.shared } == householdId }
    FormPage(text(if (rule == null) R.string.rules_new else R.string.rules_edit), text(R.string.common_save), save, ready && categoryId != null, act.busy, dirty) {
        GroupTitle(text(R.string.rules_conditions))
        Words(merchant, R.string.rules_field_merchant) { merchant = it }
        Words(contains, R.string.rules_field_contains) { contains = it }
        Choice(listOf(RuleSign.ANY to text(R.string.rules_sign_any), RuleSign.OUT to text(R.string.m_flow_out), RuleSign.IN to text(R.string.m_flow_in)), sign) { sign = it }
        if (!more) GroupCard { ListRow(text(R.string.m_rules_more), onClick = { more = true }) { Icon(painterResource(R.drawable.ic_expand_more), null, tint = MaterialTheme.colorScheme.onSurfaceVariant) } }
        else {
            Words(startsWith, R.string.rules_field_startsWith) { startsWith = it }
            GroupCard { PickRow(text(R.string.rules_field_account), book.account(accountId)?.name ?: text(R.string.rules_anyAccount)) { picking = Part.ACCOUNT } }
            Limit(min, R.string.rules_field_amountMin, !amounts) { min = it }
            Limit(max, R.string.rules_field_amountMax, !amounts) { max = it }
            if (!amounts) Text(text(R.string.rules_error_amount), Modifier.padding(horizontal = 8.dp).semantics { liveRegion = LiveRegionMode.Polite }, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
            if (min.isNotBlank() || max.isNotBlank()) GroupCard { PickRow(text(R.string.rules_field_currency), currency) { picking = Part.CURRENCY } }
        }
        if (ready) Matching(conditions)
        GroupTitle(text(R.string.rules_action))
        GroupCard {
            PickRow(text(R.string.tx_field_category), book.category(categoryId)?.path ?: text(R.string.m_op_choose)) { picking = Part.CATEGORY }
            if (householdId == null && book.shareable(shareWith).isNotEmpty()) {
                RowDivider()
                PickRow(text(R.string.rules_field_share), book.household(shareWith)?.name ?: text(R.string.rules_share_no)) { picking = Part.SHARE }
            }
            if (shareWith == null && charges.isNotEmpty()) {
                RowDivider()
                PickRow(text(R.string.m_rules_charge), charges.firstOrNull { it.id == chargeId }?.name ?: text(R.string.m_rules_noCharge)) { picking = Part.CHARGE }
            }
        }
        Words(name, R.string.rules_field_name) { name = it }
        if (rule != null) DangerButton(text(R.string.rules_delete)) { deleting = true }
    }
    val close = { picking = null }
    when (picking) {
        Part.CATEGORY -> CategorySheet(shareWith ?: householdId, categoryId, close, income = sign == RuleSign.IN) { categoryId = it }
        Part.ACCOUNT -> AccountSheet(book.accounts.filter { it.id == accountId || !it.archived && it.householdId == householdId }, accountId, close, all = text(R.string.rules_anyAccount)) { accountId = it?.id }
        Part.CURRENCY -> CurrencySheet(currency, close) { currency = it ?: currency }
        Part.SHARE -> ChoiceSheet(text(R.string.rules_field_share), close) {
            Rows(listOf(null) + book.shareable(shareWith), inset = 16.dp) { home -> ListRow(home?.name ?: text(R.string.rules_share_no), onClick = { shareWith = home?.id; categoryId = known.sameCategory(categoryId, shareWith ?: householdId); close() }) { Chosen(shareWith == home?.id) } }
        }
        Part.CHARGE -> ChoiceSheet(text(R.string.m_rules_charge), close) {
            Rows(listOf(null) + charges, inset = 16.dp) { charge -> ListRow(charge?.name ?: text(R.string.m_rules_noCharge), onClick = { chargeId = charge?.id; close() }) { Chosen(chargeId == charge?.id) } }
        }
        null -> {}
    }
    if (deleting && rule != null) Confirm(rule.name, text(R.string.rules_confirmDelete), text(R.string.rules_delete), { deleting = false }) { act(R.string.rules_deleted, then = navigator.closing()) { it.rules.deleteCategorisationRule(rule.id) } }
}

private fun String.typed() = trim().ifEmpty { null }

/** How many lines a rule would catch, and some of them, asked once the typing pauses: the server answers 30 times a minute. */
@Composable
private fun Matching(conditions: CategorisationRulePreviewInput) {
    var asked by remember { mutableStateOf(conditions) }
    LaunchedEffect(conditions) {
        delay(600)
        asked = conditions
    }
    val found = load("rule-preview/$asked") { it.rules.previewCategorisationRule(asked) }.keeping().state.takeIf { it.error == null }?.value ?: return
    val left = if (found.matches == 0) null else text(R.string.rules_preview_uncategorised, "count" to found.uncategorised)
    if (found.samples.isNotEmpty()) Rows(found.samples.take(3)) { line ->
        ListRow(line.title(), subtitle = shortDate(LocalDate.parse(line.date)), leading = { IconTile(book.look(line.categoryId)) }) { Amount(line.amount, plus = true) }
    }
    Footnote(listOfNotNull(text(R.string.rules_preview_matches, "count" to found.matches), left?.replaceFirstChar { it.titlecase(locale()) }?.plus("."), if (found.truncated == true) text(R.string.rules_preview_truncated) else null).joinToString(" "))
}

@Composable
private fun Words(value: String, label: Int, onChange: (String) -> Unit) =
    OutlinedTextField(value, { onChange(it.take(100)) }, Modifier.fillMaxWidth(), label = { Text(text(label)) }, singleLine = true, shape = RoundedCornerShape(16.dp), keyboardOptions = KeyboardOptions(KeyboardCapitalization.Sentences))

@Composable
private fun Limit(value: String, label: Int, wrong: Boolean, onChange: (String) -> Unit) =
    OutlinedTextField(value, { onChange(it.take(20)) }, Modifier.fillMaxWidth(), label = { Text(text(label)) }, isError = wrong, singleLine = true, shape = RoundedCornerShape(16.dp), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal))

private val TAG_HUES = listOf(Hue.PINK, Hue.BLUE, Hue.TEAL, Hue.SLATE, Hue.ORANGE, Hue.VIOLET)

@Composable
fun TagsScreen() {
    val navigator = LocalNavigator.current
    val data = load("tags") { api -> coroutineScope { (listOf(null) + api.ledger.listHouseholds().map { it.id }).map { async { api.ledger.listTags(it) } }.awaitAll().flatten().distinct().byName { it } } }
    LoadedPage(text(R.string.m_tags_title), data) { tags ->
        if (tags.isEmpty()) block("none") { Message(R.drawable.ic_sell, Hue.TEAL, text(R.string.m_tags_none), text(R.string.m_tags_how)) }
        else block("tags") {
            Column {
                Rows(tags, inset = 64.dp) { tag -> ListRow("#$tag", leading = { MenuTile(R.drawable.ic_sell, TAG_HUES[tags.indexOf(tag) % TAG_HUES.size]) }, chevron = true, onClick = { navigator.open(Route.Lines("#$tag", Filters(tag = tag))) }) }
                Footnote(text(R.string.m_tags_how))
            }
        }
    }
}
