package com.brebond.budgestify.ui.budget

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.ForecastTotals
import com.brebond.budgestify.api.models.RecurringCharge
import com.brebond.budgestify.api.models.Scenario
import com.brebond.budgestify.api.models.ScenarioCategoryOverride
import com.brebond.budgestify.api.models.ScenarioInput
import com.brebond.budgestify.api.models.ScenarioLine
import com.brebond.budgestify.api.models.ScenarioLineInput
import com.brebond.budgestify.api.models.ScenarioLineKind
import com.brebond.budgestify.api.models.Schedule
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.ui.Book
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.NO_CATEGORY
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.components.ActionIcon
import com.brebond.budgestify.ui.components.Amount
import com.brebond.budgestify.ui.components.AmountField
import com.brebond.budgestify.ui.components.Bar
import com.brebond.budgestify.ui.components.CategorySheet
import com.brebond.budgestify.ui.components.Choice
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.Confirm
import com.brebond.budgestify.ui.components.DateDialog
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.FormPage
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.IconTile
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.MainButton
import com.brebond.budgestify.ui.components.MenuTile
import com.brebond.budgestify.ui.components.Message
import com.brebond.budgestify.ui.components.PickRow
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.SectionTitle
import com.brebond.budgestify.ui.components.TextDialog
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.components.largeText
import com.brebond.budgestify.ui.decimalSeparator
import com.brebond.budgestify.ui.explanation
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.lookOfName
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.rememberChanged
import com.brebond.budgestify.ui.rememberTyped
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import com.brebond.budgestify.ui.theme.LocalPalette
import com.brebond.budgestify.ui.transactions.DangerButton
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import java.time.LocalDate
import java.time.YearMonth

private fun ScenarioLine.input() = ScenarioLineInput(name, kind, amount, schedule, chargeId)

/** The Scenario as it is, to send back with one thing changed. */
private fun Scenario.input() = ScenarioInput(name, householdId, removeChargeIds, lines.map { it.input() }, categories)

private val ScenarioLine.signed get() = if (kind == ScenarioLineKind.INCOME) amount else -amount

/** The charges a Scenario can change: those of its own plan, the User's or the Household's. */
private fun Book.chargesOf(scenario: Scenario): List<RecurringCharge> = charges.filter { !it.archived && it.householdId == scenario.householdId }

@Composable
fun ScenariosScreen() {
    val navigator = LocalNavigator.current
    val act = rememberAct()
    var naming by rememberSaveable { mutableStateOf(false) }
    var householdId by rememberSaveable { mutableStateOf<String?>(null) }
    val homes = LocalBook.current.state.value?.homes.orEmpty()
    val data = load("scenarios/${homes.joinToString { it.id }}") { api -> api.budget.listScenarios() + homes.flatMap { api.budget.listScenarios(it.id) } }
    LoadedPage(text(R.string.budget_scenarios_title), data, actions = { ActionIcon(R.drawable.ic_add, text(R.string.budget_scenarios_new)) { naming = true } }) { scenarios ->
        if (scenarios.isEmpty()) block("none") { Message(R.drawable.ic_auto_awesome, Hue.VIOLET, text(R.string.budget_scenarios_empty), text(R.string.budget_scenarios_intro), text(R.string.budget_scenarios_new), { naming = true }) }
        else block("all") {
            Column {
                Rows(scenarios.distinctBy { it.id }, inset = 64.dp) { scenario ->
                    val changes = scenario.lines.size + scenario.removeChargeIds.size + scenario.categories.size
                    val whose = text(R.string.budget_scenario_personal).takeIf { scenario.householdId == null } ?: text(R.string.budget_scenario_forHousehold, "name" to (book.household(scenario.householdId)?.name ?: ""))
                    ListRow(scenario.name, subtitle = "$whose · ${text(R.string.m_scenario_changes, "count" to changes)}", leading = { MenuTile(R.drawable.ic_auto_awesome, Hue.VIOLET) }, chevron = true, onClick = { navigator.open(Route.Scenario(scenario.id)) })
                }
                Footnote(text(R.string.m_scenario_safe))
            }
        }
    }
    if (naming) ChoiceSheet(text(R.string.budget_scenarios_new), { naming = false }) {
        var name by rememberSaveable { mutableStateOf("") }
        OutlinedTextField(name, { name = it.take(100) }, Modifier.fillMaxWidth(), label = { Text(text(R.string.budget_scenario_name)) }, placeholder = { Text(text(R.string.m_scenario_example)) }, singleLine = true, shape = RoundedCornerShape(16.dp), keyboardOptions = KeyboardOptions(KeyboardCapitalization.Sentences))
        if (homes.isNotEmpty()) Choice(listOf(null to text(R.string.balances_you)) + homes.map { it.id to it.name }, householdId) { householdId = it }
        MainButton(text(R.string.budget_scenario_create), {
            var made: String? = null
            act(then = { naming = false; made?.let { navigator.open(Route.Scenario(it)) } }) { made = it.budget.createScenario(ScenarioInput(name.trim(), householdId)).id }
        }, enabled = name.isNotBlank() && !act.busy)
    }
}

private class ScenarioData(val scenario: Scenario, val totals: List<ForecastTotals>, val delta: List<ForecastTotals>)

private enum class Adding { MENU, REMOVE, REPLACE, CATEGORY, RENAME, DELETE }

@Composable
fun ScenarioScreen(id: String) {
    val navigator = LocalNavigator.current
    val act = rememberAct()
    val decimal = decimalSeparator(locale())
    var adding by rememberSaveable { mutableStateOf<Adding?>(null) }
    var amountOf by rememberSaveable { mutableStateOf<String?>(null) }
    var restoring by rememberSaveable { mutableStateOf<String?>(null) }
    val month = YearMonth.now().toString()
    val data = load("scenario/$id") { api ->
        coroutineScope {
            val scenario = async { api.budget.getScenario(id) }
            val result = api.budget.evaluateScenario(id, month)
            ScenarioData(scenario.await(), result.totals, result.delta)
        }
    }
    val change = { with: ScenarioInput -> act(R.string.budget_scenario_saved) { it.budget.updateScenario(id, with) } }
    LoadedPage(text(R.string.m_scenario_title), data, actions = {
        ActionIcon(R.drawable.ic_edit, text(R.string.m_scenario_rename)) { adding = Adding.RENAME }
        ActionIcon(R.drawable.ic_delete, text(R.string.budget_scenario_delete)) { adding = Adding.DELETE }
    }) { loaded ->
        val scenario = loaded.scenario
        block("name") { Text(scenario.name, Modifier.padding(horizontal = 4.dp), style = MaterialTheme.typography.headlineLarge) }
        for (total in loaded.totals) block("total/${total.currency}") {
            val delta = loaded.delta.firstOrNull { it.currency == total.currency }?.leftToLive ?: Money(0, total.currency)
            Compared(total.leftToLive - delta, total.leftToLive, delta)
        }
        block("changes") {
            Column {
                SectionTitle(text(R.string.m_scenario_what))
                val none = scenario.lines.isEmpty() && scenario.removeChargeIds.isEmpty() && scenario.categories.isEmpty()
                if (none) Footnote(text(R.string.budget_scenario_noChanges))
                else GroupCard {
                    val rows = buildList<@Composable () -> Unit> {
                        for (line in scenario.lines) add {
                            val charge = book.charge(line.chargeId)
                            val look = charge?.let { book.look(it.categoryId) } ?: lookOfName(line.name) ?: NO_CATEGORY
                            val about = if (charge != null) text(R.string.budget_scenario_replacing, "name" to charge.name) else line.schedule.text()
                            ListRow(line.name, subtitle = about, leading = { IconTile(look) }, onClick = { navigator.open(Route.ScenarioLine(id, line.chargeId, line.id)) }) { Amount(line.signed) }
                        }
                        for (chargeId in scenario.removeChargeIds) add {
                            val charge = book.charge(chargeId)
                            ListRow(charge?.name ?: text(R.string.budget_scenario_goneCharge), subtitle = text(R.string.m_scenario_removed), leading = { IconTile(charge?.let { book.look(it.categoryId) } ?: NO_CATEGORY) }, onClick = { restoring = chargeId }) {
                                charge?.currentAmount?.let { Amount(-it, plus = true) }
                            }
                        }
                        for (set in scenario.categories) add {
                            ListRow(book.category(set.categoryId)?.name ?: "?", subtitle = text(R.string.m_scenario_category), leading = { IconTile(book.look(set.categoryId)) }, onClick = { amountOf = set.categoryId }) { Amount(set.amount) }
                        }
                    }
                    rows.forEachIndexed { index, row ->
                        if (index > 0) RowDivider(72.dp)
                        row()
                    }
                }
                Footnote(text(R.string.m_scenario_safe))
            }
        }
        block("add") { FilledTonalButton({ adding = Adding.MENU }, Modifier.fillMaxWidth().heightIn(min = 56.dp)) { Text(text(R.string.budget_scenario_addLine), style = MaterialTheme.typography.titleMedium) } }
    }
    val scenario = data.state.value?.scenario ?: return
    if (LocalBook.current.state.value == null) return
    val close = { adding = null }
    val touched = scenario.removeChargeIds + scenario.lines.mapNotNull { it.chargeId }
    when (adding) {
        Adding.MENU -> ChoiceSheet(text(R.string.budget_scenario_addLine), close) {
            GroupCard {
                ListRow(text(R.string.m_scenario_new), subtitle = text(R.string.m_scenario_newHint), chevron = true, onClick = { close(); navigator.open(Route.ScenarioLine(id)) })
                RowDivider()
                ListRow(text(R.string.m_scenario_replace), chevron = true, onClick = { adding = Adding.REPLACE })
                RowDivider()
                ListRow(text(R.string.m_scenario_remove), chevron = true, onClick = { adding = Adding.REMOVE })
                RowDivider()
                ListRow(text(R.string.m_scenario_setCategory), chevron = true, onClick = { adding = Adding.CATEGORY })
            }
        }
        Adding.REMOVE, Adding.REPLACE -> ChoiceSheet(text(if (adding == Adding.REMOVE) R.string.m_scenario_remove else R.string.m_scenario_replace), close) {
            val charges = book.chargesOf(scenario).filter { it.id !in touched }
            if (charges.isEmpty()) Footnote(text(R.string.budget_scenario_noCharges))
            else Rows(charges) { charge ->
                ListRow(charge.name, subtitle = charge.schedule.text(), leading = { IconTile(book.look(charge.categoryId)) }, onClick = {
                    if (adding == Adding.REMOVE) change(scenario.input().copy(removeChargeIds = scenario.removeChargeIds + charge.id)) else navigator.open(Route.ScenarioLine(id, charge.id))
                    close()
                }) { Amount(charge.currentAmount) }
            }
        }
        Adding.CATEGORY -> CategorySheet(scenario.householdId, null, close) { amountOf = it }
        Adding.RENAME -> TextDialog(text(R.string.m_scenario_rename), scenario.name, close, R.string.budget_scenario_saved, empty = false) { api, name -> api.budget.updateScenario(id, scenario.input().copy(name = name)) }
        Adding.DELETE -> Confirm(scenario.name, text(R.string.budget_scenario_confirmDelete), text(R.string.budget_scenario_delete), close) { act(R.string.budget_scenario_deleted, then = navigator.closing()) { it.budget.deleteScenario(id) } }
        null -> {}
    }
    restoring?.let { chargeId ->
        Confirm(book.charge(chargeId)?.name ?: text(R.string.budget_scenario_goneCharge), text(R.string.m_scenario_restoreBody), text(R.string.m_scenario_restore), { restoring = null }) { change(scenario.input().copy(removeChargeIds = scenario.removeChargeIds - chargeId)) }
    }
    amountOf?.let { categoryId ->
        val before = scenario.categories.firstOrNull { it.categoryId == categoryId }
        val currency = before?.amount?.currency ?: data.state.value?.totals?.firstOrNull()?.currency ?: book.accounts.firstOrNull()?.currency ?: "CAD"
        var typed by rememberSaveable(categoryId) { mutableStateOf(before?.amount?.abs()?.input(decimal).orEmpty()) }
        val amount = Money.parse(typed, currency, decimal)?.takeIf { it.minor >= 0 }
        val others = scenario.categories.filter { it !== before } // the same category can have one per currency
        ChoiceSheet(book.category(categoryId)?.path ?: "?", { amountOf = null }) {
            AmountField(typed, { typed = it }, currency, text(R.string.budget_scenario_amount))
            Footnote(text(R.string.budget_scenario_categoriesHint))
            MainButton(text(R.string.common_save), { amountOf = null; change(scenario.input().copy(categories = others + ScenarioCategoryOverride(categoryId, amount!!))) }, enabled = amount != null)
            if (before != null) DangerButton(text(R.string.budget_scenario_deleteLine)) { amountOf = null; change(scenario.input().copy(categories = others)) }
        }
    }
}

@Composable
private fun Compared(today: Money, then: Money, delta: Money) = GroupCard {
    Column(Modifier.padding(20.dp), Arrangement.spacedBy(12.dp)) {
        val before = @Composable {
            Text(text(R.string.m_day_today), color = MaterialTheme.colorScheme.onSurfaceVariant)
            Text(today.text(), style = MaterialTheme.typography.titleLarge)
        }
        val after = @Composable {
            Text(text(R.string.m_scenario_with), color = MaterialTheme.colorScheme.onSurfaceVariant)
            Text(then.text(), style = MaterialTheme.typography.titleLarge, color = if (then.isNegative) MaterialTheme.colorScheme.error else LocalPalette.current.income)
        }
        if (largeText) {
            Column { before() }
            Column { after() }
        } else Row {
            Column(Modifier.weight(1f)) { before() }
            Column(horizontalAlignment = Alignment.End) { after() }
        }
        val most = if (today.minor > then.minor) today else then
        Bar(if (most.minor > 0) then.shareOf(most) else 0f, MaterialTheme.colorScheme.primary, height = 12.dp)
        if (delta.minor == 0L) Text(text(R.string.m_scenario_same), color = MaterialTheme.colorScheme.onSurfaceVariant)
        else Text(text(if (delta.isNegative) R.string.m_scenario_less else R.string.m_scenario_more, "amount" to delta.abs().text()), color = if (delta.isNegative) MaterialTheme.colorScheme.error else LocalPalette.current.income)
    }
}

/** A line of a Scenario: something new, or a Recurring charge with another amount or pace. */
@Composable
fun ScenarioLineScreen(route: Route.ScenarioLine) {
    val state = load("scenario-line/${route.scenarioId}") { it.budget.getScenario(route.scenarioId) }.state
    val scenario = state.value
    if (scenario != null && LocalBook.current.state.value != null) return LineForm(route, scenario)
    FormPage(text(R.string.budget_scenario_newLine), text(R.string.common_save), {}, enabled = false, busy = state.loading, dirty = false) { state.error?.let { Footnote(text(it.explanation())) } }
}

@Composable
private fun LineForm(route: Route.ScenarioLine, scenario: Scenario) {
    val navigator = LocalNavigator.current
    val act = rememberAct()
    val decimal = decimalSeparator(locale())
    val line = scenario.lines.firstOrNull { it.id == route.lineId }
    val charge = book.charge(route.chargeId)
    val before = line?.signed ?: charge?.currentAmount
    val firstName = line?.name ?: charge?.name.orEmpty()
    var income by rememberTyped("income") { mutableStateOf(before != null && !before.isNegative) }
    var typed by rememberTyped("typed") { mutableStateOf(before?.abs()?.input(decimal).orEmpty()) }
    var name by rememberTyped("name") { mutableStateOf(firstName) }
    var schedule by rememberTyped("schedule", ScheduleSaver) { mutableStateOf(line?.schedule ?: charge?.schedule ?: Schedule(1, Schedule.Unit.MONTH, YearMonth.now().atDay(1).toString())) }
    var repeating by rememberTyped("repeating") { mutableStateOf(false) }
    var starting by rememberTyped("starting") { mutableStateOf(false) }
    val currency = before?.currency ?: book.household(scenario.householdId)?.referenceCurrency ?: book.accounts.firstOrNull()?.currency ?: "CAD"
    val amount = Money.parse(typed, currency, decimal)?.takeIf { it.minor > 0 }
    val others = scenario.lines.filter { it.id != line?.id }.map { it.input() }
    val send = { lines: List<ScenarioLineInput> -> act(R.string.budget_scenario_saved, then = navigator.closing()) { it.budget.updateScenario(scenario.id, scenario.input().copy(lines = lines)) } }
    val save = { send(others + ScenarioLineInput(name.trim(), if (income) ScenarioLineKind.INCOME else ScenarioLineKind.CHARGE, amount!!, schedule, route.chargeId)) }
    FormPage(text(if (route.chargeId != null) R.string.m_scenario_replace else R.string.budget_scenario_newLine), text(R.string.common_save), save, amount != null && name.isNotBlank(), act.busy, rememberChanged(income, typed, name, schedule)) {
        Choice(listOf(false to text(R.string.tx_kind_spending), true to text(R.string.tx_kind_income)), income) { income = it }
        AmountField(typed, { typed = it }, currency, text(R.string.budget_scenario_amount), focused = before == null)
        OutlinedTextField(name, { name = it }, Modifier.fillMaxWidth(), label = { Text(text(R.string.budget_scenario_lineName)) }, singleLine = true, shape = RoundedCornerShape(16.dp), keyboardOptions = KeyboardOptions(KeyboardCapitalization.Sentences))
        GroupCard {
            PickRow(text(R.string.m_charge_repeat), schedule.copy(end = null, count = null).text().substringBefore(',')) { repeating = true }
            RowDivider()
            PickRow(text(R.string.budget_scenario_start), shortDate(LocalDate.parse(schedule.start))) { starting = true }
        }
        if (line != null) DangerButton(text(R.string.budget_scenario_deleteLine)) { send(others) }
    }
    if (repeating) RepeatSheet(schedule, { repeating = false }) { schedule = it }
    if (starting) DateDialog(LocalDate.parse(schedule.start), { starting = false }) { schedule = schedule.copy(start = it.toString()) }
}
