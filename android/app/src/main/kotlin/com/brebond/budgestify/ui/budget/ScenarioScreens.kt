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
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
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
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.FormPage
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.HistorySheet
import com.brebond.budgestify.ui.components.IconTile
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.MainButton
import com.brebond.budgestify.ui.components.MenuTile
import com.brebond.budgestify.ui.components.Message
import com.brebond.budgestify.ui.components.Notice
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.SectionTitle
import com.brebond.budgestify.ui.components.SwitchRow
import com.brebond.budgestify.ui.components.TextDialog
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.components.largeText
import com.brebond.budgestify.ui.day
import com.brebond.budgestify.ui.decimalSeparator
import com.brebond.budgestify.ui.explanation
import com.brebond.budgestify.ui.keeping
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.lookOfName
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.rememberChanged
import com.brebond.budgestify.ui.rememberFollowed
import com.brebond.budgestify.ui.rememberTyped
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import com.brebond.budgestify.ui.theme.LocalPalette
import com.brebond.budgestify.ui.transactions.DangerButton
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import java.time.YearMonth

private val ScenarioLine.signed get() = if (kind == ScenarioLineKind.INCOME) amount else -amount

/** The charges a Scenario can change. */
private fun Book.chargesOf(scenario: Scenario): List<RecurringCharge> = charges.filter { !it.archived && scenario.covers(it) }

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
                    ListRow(scenario.name, subtitle = "$whose · ${text(R.string.m_scenario_changes, "count" to changes)} · ${shortDate(scenario.updatedAt.day())}", leading = { MenuTile(R.drawable.ic_auto_awesome, Hue.VIOLET) }, chevron = true, onClick = { navigator.open(Route.Scenario(scenario.id)) })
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

private class ScenarioData(val scenario: Scenario, val totals: List<ForecastTotals>, val delta: List<ForecastTotals>, val ignored: Int)

private enum class Adding { MENU, REMOVE, REPLACE, CATEGORY, RENAME, HISTORY, DELETE }

@Composable
fun ScenarioScreen(id: String) {
    val navigator = LocalNavigator.current
    val act = rememberAct()
    var adding by rememberSaveable { mutableStateOf<Adding?>(null) }
    var amountOf by rememberSaveable { mutableStateOf<String?>(null) }
    var amountIn by rememberSaveable { mutableStateOf<String?>(null) }
    // An idea often starts later than this month.
    var month by rememberFollowed(YearMonth.now().toString())
    var saved by remember { mutableStateOf<Scenario?>(null) }
    val data = load("scenario/$id/$month") { api ->
        coroutineScope {
            val scenario = async { api.budget.getScenario(id) }
            val result = api.budget.evaluateScenario(id, month)
            ScenarioData(scenario.await(), result.totals, result.delta, result.ignoredChargeIds.size)
        }
    }.keeping()
    val latest = data.state.value?.scenario?.latest(saved)
    LoadedPage(text(R.string.m_scenario_title), data, actions = {
        ActionIcon(R.drawable.ic_edit, text(R.string.m_scenario_rename)) { adding = Adding.RENAME }
        ActionIcon(R.drawable.ic_delete, text(R.string.budget_scenario_delete)) { adding = Adding.DELETE }
    }, choices = {
        if (latest != null) block("name") {
            Column(Modifier.padding(horizontal = 4.dp)) {
                Text(latest.name, style = MaterialTheme.typography.headlineLarge)
                Text(book.household(latest.householdId)?.name ?: text(R.string.budget_scenario_personal), color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        block("month") { MonthPicker(YearMonth.parse(month)) { month = it.toString() } }
    }) { loaded ->
        val scenario = loaded.scenario.latest(saved)
        for (total in loaded.totals) block("total/${total.currency}") {
            val delta = loaded.delta.firstOrNull { it.currency == total.currency }?.leftToLive ?: Money(0, total.currency)
            Compared(total.leftToLive - delta, total.leftToLive, delta)
        }
        block("changes") {
            Column {
                SectionTitle(text(R.string.m_scenario_what))
                val rows = buildList<@Composable () -> Unit> {
                    for (line in scenario.lines) add {
                        val charge = book.charge(line.chargeId)
                        val look = charge?.let { book.look(it.categoryId) } ?: lookOfName(line.name) ?: NO_CATEGORY
                        val about = if (charge != null) text(R.string.budget_scenario_replacing, "name" to charge.name) else line.schedule.text()
                        ListRow(line.name, subtitle = about, leading = { IconTile(look) }, onClick = { navigator.open(Route.ScenarioLine(id, line.chargeId, line.id)) }) { Amount(line.signed) }
                    }
                    // One that is gone is only counted, below: there is nothing to say of it.
                    for (charge in scenario.removeChargeIds.mapNotNull { book.charge(it) }) add {
                        ListRow(charge.name, subtitle = text(R.string.m_scenario_removed), leading = { IconTile(book.look(charge.categoryId)) }, onClick = { adding = Adding.REMOVE }) { Amount(-charge.currentAmount, plus = true) }
                    }
                    for (set in scenario.categories) add {
                        ListRow(book.category(set.categoryId)?.name ?: text(R.string.budget_whatif_unknownCategory), subtitle = text(R.string.m_scenario_category), leading = { IconTile(book.look(set.categoryId)) }, onClick = { amountOf = set.categoryId; amountIn = set.amount.currency }) { Amount(set.amount) }
                    }
                }
                if (rows.isEmpty()) Footnote(text(R.string.budget_scenario_noChanges))
                else GroupCard {
                    rows.forEachIndexed { index, row ->
                        if (index > 0) RowDivider(72.dp)
                        row()
                    }
                }
                Footnote(text(R.string.m_scenario_safe))
            }
        }
        if (loaded.ignored > 0) block("ignored") { Notice(R.drawable.ic_warning, text(R.string.budget_scenario_ignored, "count" to loaded.ignored)) }
        block("add") { FilledTonalButton({ adding = Adding.MENU }, Modifier.fillMaxWidth().heightIn(min = 56.dp)) { Text(text(R.string.budget_scenario_addLine), style = MaterialTheme.typography.titleMedium) } }
        block("more") {
            GroupCard {
                // The figure above comes from the charges: what a category is set to only shows there.
                ListRow(text(R.string.m_scenario_byCategory), leading = { MenuTile(R.drawable.ic_bar_chart, Hue.VIOLET) }, chevron = true, onClick = { navigator.open(Route.Comparison(id, month)) })
                RowDivider(64.dp)
                ListRow(text(R.string.budget_scenario_history), leading = { MenuTile(R.drawable.ic_history, Hue.BLUE) }, chevron = true, onClick = { adding = Adding.HISTORY })
            }
        }
    }
    val scenario = latest ?: return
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
        Adding.REMOVE -> StopSheet(scenario, close) { saved = it }
        Adding.REPLACE -> ChoiceSheet(text(R.string.m_scenario_replace), close) {
            val charges = book.chargesOf(scenario).filter { it.id !in touched }
            if (charges.isEmpty()) Footnote(text(R.string.budget_scenario_noCharges))
            else Rows(charges) { charge ->
                ListRow(charge.name, subtitle = charge.schedule.text(), leading = { IconTile(book.look(charge.categoryId)) }, onClick = { navigator.open(Route.ScenarioLine(id, charge.id)); close() }) { Amount(charge.currentAmount) }
            }
        }
        Adding.CATEGORY -> CategorySheet(scenario.householdId, null, close) { amountOf = it; amountIn = null }
        Adding.RENAME -> TextDialog(text(R.string.m_scenario_rename), scenario.name, close, R.string.budget_scenario_saved, empty = false) { api, name -> saved = api.save(scenario) { it.input().copy(name = name) } }
        Adding.HISTORY -> HistorySheet("scenario/$id", close) { it.budget.getScenarioHistory(id) }
        Adding.DELETE -> Confirm(scenario.name, text(R.string.budget_scenario_confirmDelete), text(R.string.budget_scenario_delete), close) { act(R.string.budget_scenario_deleted, then = navigator.closing()) { it.budget.deleteScenario(id) } }
        null -> {}
    }
    amountOf?.let { categoryId -> CategoryAmountSheet(scenario, categoryId, amountIn, { amountOf = null }) { saved = it } }
}

/** The charges the Scenario does without, several at once. */
@Composable
private fun StopSheet(scenario: Scenario, onClose: () -> Unit, onSaved: (Scenario) -> Unit) {
    val act = rememberAct()
    // One that a line already replaces cannot be stopped too.
    val replaced = scenario.lines.mapNotNull { it.chargeId }
    val charges = book.chargesOf(scenario).filter { it.id !in replaced }
    var stopped by rememberSaveable { mutableStateOf(scenario.removeChargeIds) }
    ChoiceSheet(text(R.string.m_scenario_remove), onClose) {
        if (charges.isEmpty()) return@ChoiceSheet Footnote(text(R.string.budget_scenario_noCharges))
        Rows(charges) { charge ->
            SwitchRow(charge.name, charge.id in stopped, subtitle = "${charge.currentAmount.text(plus = true)} · ${charge.schedule.text()}", leading = { IconTile(book.look(charge.categoryId)) }) { on -> stopped = if (on) stopped + charge.id else stopped - charge.id }
        }
        MainButton(text(R.string.common_save), {
            act(R.string.budget_scenario_saved, then = onClose) { api ->
                // Those that are not listed, archived ones, stay as they were.
                val listed = charges.map { it.id }
                onSaved(api.save(scenario) { now -> now.input().copy(removeChargeIds = now.removeChargeIds.filter { it !in listed } + listed.filter { it in stopped }) })
            }
        }, enabled = !act.busy)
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
    // As it was opened: what somebody else changes since refuses the save.
    var opened by remember { mutableStateOf<Scenario?>(null) }
    SideEffect { if (opened == null && !state.loading) opened = state.value }
    val scenario = opened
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
    val currency = before?.currency ?: book.household(scenario.householdId)?.referenceCurrency ?: book.usualCurrency
    val amount = Money.parse(typed, currency, decimal)?.takeIf { it.minor > 0 }
    val send = { change: (Scenario) -> ScenarioInput -> act(R.string.budget_scenario_saved, then = navigator.closing()) { it.save(scenario, change) } }
    val save = {
        val typedLine = ScenarioLineInput(name.trim(), if (income) ScenarioLineKind.INCOME else ScenarioLineKind.CHARGE, amount!!, schedule, route.chargeId)
        send { now ->
            // Every save gives the lines new ids: it was changed while this form was put away.
            if (route.lineId != null && line == null) throw scenarioChanged()
            // One whose charge is gone was left out: it becomes a line of its own.
            if (line == null) now.input().copy(lines = now.lines.map { it.input() } + typedLine)
            else if (now.lines.none { it.id == line.id }) now.input().copy(lines = now.lines.map { it.input() } + typedLine.copy(chargeId = null))
            else now.input().copy(lines = now.lines.map { if (it.id == line.id) typedLine else it.input() })
        }
    }
    FormPage(text(if (route.chargeId != null) R.string.m_scenario_replace else R.string.budget_scenario_newLine), text(R.string.common_save), save, amount != null && name.isNotBlank() && schedule.isValid, act.busy, rememberChanged(income, typed, name, schedule)) {
        Choice(listOf(false to text(R.string.tx_kind_spending), true to text(R.string.tx_kind_income)), income) { income = it }
        AmountField(typed, { typed = it }, currency, text(R.string.budget_scenario_amount), focused = before == null)
        OutlinedTextField(name, { name = it }, Modifier.fillMaxWidth(), label = { Text(text(R.string.budget_scenario_lineName)) }, singleLine = true, shape = RoundedCornerShape(16.dp), keyboardOptions = KeyboardOptions(KeyboardCapitalization.Sentences))
        ScheduleFields(schedule) { schedule = it }
        if (line != null) DangerButton(text(R.string.budget_scenario_deleteLine)) { send { now -> now.input().copy(lines = now.lines.filter { it.id != line.id }.map { it.input() }) } }
    }
}
