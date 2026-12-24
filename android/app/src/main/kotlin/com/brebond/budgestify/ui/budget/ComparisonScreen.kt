package com.brebond.budgestify.ui.budget

import androidx.annotation.StringRes
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.BaselineInput
import com.brebond.budgestify.api.models.ComparisonRow
import com.brebond.budgestify.api.models.ComparisonTotals
import com.brebond.budgestify.api.models.Scenario
import com.brebond.budgestify.api.models.ScenarioCategoryOverride
import com.brebond.budgestify.api.models.ScenarioComparison
import com.brebond.budgestify.api.models.ScenarioComparisonInput
import com.brebond.budgestify.api.models.ScenarioLineKind
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.Look
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.components.AmountField
import com.brebond.budgestify.ui.components.CategorySheet
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.IconTile
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.MainButton
import com.brebond.budgestify.ui.components.Notice
import com.brebond.budgestify.ui.components.PickRow
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.SectionTitle
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.components.largeText
import com.brebond.budgestify.ui.decimalSeparator
import com.brebond.budgestify.ui.keeping
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.LocalPalette
import com.brebond.budgestify.ui.transactions.DangerButton
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import java.time.YearMonth

private data class ComparisonData(val scenario: Scenario, val comparison: ScenarioComparison)

private enum class ComparisonPick { MONTHS, CATEGORY }

/**
 * What a Scenario changes in each category and in the income of a month, and the amounts it sets for some categories. A
 * month to come is compared with a typical one made of the last ones, the others with what happened.
 */
@Composable
fun ComparisonScreen(route: Route.Comparison) {
    var month by rememberSaveable { mutableStateOf(route.month) }
    var lookBack by rememberSaveable { mutableIntStateOf(6) }
    var picking by rememberSaveable { mutableStateOf<ComparisonPick?>(null) }
    var categoryId by rememberSaveable { mutableStateOf<String?>(null) }
    var currency by rememberSaveable { mutableStateOf<String?>(null) }
    val known = LocalBook.current.state.value
    val data = load("comparison/${route.scenarioId}/$month/$lookBack") { api ->
        coroutineScope {
            val scenario = async { api.budget.getScenario(route.scenarioId) }
            val comparison = api.budget.compareScenario(route.scenarioId, ScenarioComparisonInput(month, BaselineInput(BaselineInput.Mode.MEDIANS, lookBack)))
            ComparisonData(scenario.await(), comparison)
        }
    }.keeping()
    var saved by remember { mutableStateOf<Scenario?>(null) }
    LoadedPage(text(R.string.m_scenario_byCategory), data, choices = { block("month") { MonthPicker(YearMonth.parse(month)) { month = it.toString() } } }) { (scenario, comparison) ->
        for (total in comparison.totals) block("total/${total.currency}") { Totals(total) }
        block("basis") {
            Column {
                if (comparison.totals.isEmpty()) Footnote(text(R.string.budget_whatif_empty))
                val typical = comparison.basis == ScenarioComparison.Basis.MEDIANS
                if (typical) GroupCard { PickRow(text(R.string.m_scenario_lookBack), text(R.string.m_scenario_lookBackMonths, "count" to lookBack)) { picking = ComparisonPick.MONTHS } }
                Footnote(if (typical) text(R.string.budget_whatif_basis_medians, "count" to comparison.monthsUsed) else text(R.string.budget_whatif_basis_actuals))
            }
        }
        val ignored = comparison.ignoredChargeIds.size + comparison.ignoredCategoryIds.size
        if (ignored > 0) block("ignored") { Notice(R.drawable.ic_warning, text(R.string.budget_whatif_ignored, "count" to ignored)) }
        val set = { row: ComparisonRow -> scenario.categories.any { it.categoryId == row.categoryId && it.amount.currency == row.scenario.currency } }
        val open = { row: ComparisonRow -> categoryId = row.categoryId; currency = row.scenario.currency }
        compared(comparison, ScenarioLineKind.INCOME, R.string.budget_whatif_income, set, open)
        compared(comparison, ScenarioLineKind.CHARGE, R.string.budget_whatif_spending, set, open)
        block("set") {
            Column {
                FilledTonalButton({ currency = comparison.currency; picking = ComparisonPick.CATEGORY }, Modifier.fillMaxWidth().heightIn(min = 56.dp)) { Text(text(R.string.m_scenario_setCategory), style = MaterialTheme.typography.titleMedium) }
                Footnote(text(R.string.m_scenario_byCategoryHint))
            }
        }
    }
    val scenario = data.state.value?.scenario?.latest(saved) ?: return
    if (known == null) return
    val close = { picking = null }
    when (picking) {
        ComparisonPick.MONTHS -> ChoiceSheet(text(R.string.m_scenario_lookBack), close) {
            Rows(listOf(3, 6, 12, 24), inset = 16.dp) { count -> ListRow(text(R.string.m_scenario_lookBackMonths, "count" to count), onClick = { lookBack = count; close() }) { Chosen(count == lookBack) } }
        }
        ComparisonPick.CATEGORY -> CategorySheet(scenario.householdId, null, close) { categoryId = it }
        null -> {}
    }
    categoryId?.let { id -> CategoryAmountSheet(scenario, id, currency, { categoryId = null }) { saved = it } }
}

/** Between two changes, what was just saved is newer than what is on screen, which is still being read again. */
fun Scenario.latest(saved: Scenario?): Scenario = if (saved != null && saved.updatedAt >= updatedAt) saved else this

/** Sets what a category comes to in the Scenario, whatever it comes to without it. It can have one amount per currency. */
@Composable
fun CategoryAmountSheet(scenario: Scenario, categoryId: String, currency: String?, onClose: () -> Unit, onSaved: (Scenario) -> Unit) {
    val act = rememberAct()
    val decimal = decimalSeparator(locale())
    val of = currency ?: book.household(scenario.householdId)?.referenceCurrency ?: book.currency
    val isThis = { set: ScenarioCategoryOverride -> set.categoryId == categoryId && set.amount.currency == of }
    val before = scenario.categories.firstOrNull(isThis)
    var typed by rememberSaveable(categoryId, of) { mutableStateOf(before?.amount?.input(decimal).orEmpty()) }
    val amount = Money.parse(typed, of, decimal)?.takeIf { !it.isNegative }
    val save = { set: ScenarioCategoryOverride? ->
        act(R.string.budget_scenario_saved, then = onClose) { api -> onSaved(api.save(scenario) { now -> now.input().copy(categories = now.categories.filterNot(isThis) + listOfNotNull(set)) }) }
    }
    ChoiceSheet(book.category(categoryId)?.path ?: text(R.string.budget_whatif_unknownCategory), onClose) {
        AmountField(typed, { typed = it }, of, text(R.string.budget_scenario_amount), focused = true)
        Footnote(text(R.string.budget_scenario_categoriesHint))
        MainButton(text(R.string.common_save), { save(ScenarioCategoryOverride(categoryId, amount!!)) }, enabled = amount != null && !act.busy)
        if (before != null) DangerButton(text(R.string.budget_scenario_deleteLine)) { save(null) }
    }
}

@Composable
private fun Totals(total: ComparisonTotals) = GroupCard {
    ComparedRow(text(R.string.budget_whatif_income), total.baseline.income, total.scenario.income, total.delta.income, upIsGood = true)
    RowDivider()
    ComparedRow(text(R.string.budget_whatif_spending), total.baseline.spending, total.scenario.spending, total.delta.spending, upIsGood = false)
    RowDivider()
    ComparedRow(text(R.string.budget_whatif_leftOver), total.baseline.leftOver, total.scenario.leftOver, total.delta.leftOver, upIsGood = true)
}

private fun LazyListScope.compared(comparison: ScenarioComparison, kind: ScenarioLineKind, @StringRes title: Int, isSet: (ComparisonRow) -> Boolean, onOpen: (ComparisonRow) -> Unit) {
    val rows = comparison.rows.filter { it.kind == kind }.sortedByDescending { it.scenario.minor }
    if (rows.isNotEmpty()) block(title) {
        Column {
            SectionTitle(text(title))
            Rows(rows) { row ->
                val category = book.category(row.categoryId)
                ComparedRow(
                    category?.name ?: text(if (row.categoryId == null) R.string.budget_whatif_uncategorised else R.string.budget_whatif_unknownCategory),
                    row.baseline, row.scenario, row.delta, upIsGood = kind == ScenarioLineKind.INCOME, look = book.look(row.categoryId), isSet = isSet(row),
                    // No amount can be set without a category.
                    onClick = if (category == null) null else ({ onOpen(row) }),
                )
            }
        }
    }
}

/** An amount with the Scenario, and what it is without it when that differs. */
@Composable
private fun ComparedRow(title: String, base: Money, with: Money, delta: Money, upIsGood: Boolean, look: Look? = null, isSet: Boolean = false, onClick: (() -> Unit)? = null) = ListRow(
    title, subtitle = if (isSet) text(R.string.m_scenario_baseSet, "amount" to base.text()) else if (delta.isZero) null else text(R.string.m_scenario_base, "amount" to base.text()),
    leading = look?.let { { IconTile(it) } }, onClick = onClick,
) {
    Column(horizontalAlignment = if (largeText) Alignment.Start else Alignment.End) {
        Text(with.text(), style = MaterialTheme.typography.bodyLarge)
        if (!delta.isZero) Text(delta.text(plus = true), style = MaterialTheme.typography.bodyMedium, color = if (delta.isNegative == upIsGood) MaterialTheme.colorScheme.error else LocalPalette.current.income)
    }
}
