package com.brebond.budgestify.ui.budget

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.Account
import com.brebond.budgestify.api.models.ChargeSuggestion
import com.brebond.budgestify.api.models.RecurringCharge
import com.brebond.budgestify.api.models.RecurringChargeInput
import com.brebond.budgestify.api.models.Schedule
import com.brebond.budgestify.api.models.Transaction
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.session.Api
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.components.AccountSheet
import com.brebond.budgestify.ui.components.AmountField
import com.brebond.budgestify.ui.components.CategorySheet
import com.brebond.budgestify.ui.components.Choice
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.Confirm
import com.brebond.budgestify.ui.components.DateDialog
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.FormPage
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.GroupTitle
import com.brebond.budgestify.ui.components.HistorySheet
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.PickRow
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.SwitchRow
import com.brebond.budgestify.ui.components.Value
import com.brebond.budgestify.ui.decimalSeparator
import com.brebond.budgestify.ui.explanation
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.rememberChanged
import com.brebond.budgestify.ui.rememberTyped
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.transactions.DangerButton
import com.brebond.budgestify.ui.transactions.ShareRow
import kotlinx.serialization.json.Json
import java.time.LocalDate

/** Where the form starts from: a charge to change, a Transaction that will come back, a suggestion, or nothing. */
private class Origin(val charge: RecurringCharge? = null, val line: Transaction? = null, val suggestion: ChargeSuggestion? = null)

private suspend fun origin(api: Api, route: Route.EditCharge) = Origin(
    route.id?.let { api.recurring.getRecurringCharge(it) },
    route.transactionId?.let { api.ledger.getTransaction(it) },
    route.suggestion?.let { key -> api.recurring.listChargeSuggestions().firstOrNull { it.key == key } },
)

@Composable
fun EditChargeScreen(route: Route.EditCharge) {
    val state = load("edit-charge/$route") { origin(it, route) }.state
    val origin = state.value
    if (origin != null && LocalBook.current.state.value != null) return ChargeForm(origin)
    FormPage(text(R.string.recurring_edit), text(R.string.common_save), {}, enabled = false, busy = state.loading, dirty = false) { state.error?.let { Footnote(text(it.explanation())) } }
}

private enum class Picking { CATEGORY, ACCOUNT, REPEAT, DAY, START, END, UNTIL, SINCE }

/** The first day of a new amount. */
private enum class Since { TODAY, DATE, START }

val ScheduleSaver = Saver<Schedule, String>({ Json.encodeToString(it) }, { Json.decodeFromString<Schedule>(it) })

@Composable
private fun ChargeForm(origin: Origin) {
    val known = book
    val navigator = LocalNavigator.current
    val act = rememberAct()
    val decimal = decimalSeparator(locale())
    val (charge, line, found) = origin
    val before = charge?.currentAmount ?: line?.amount ?: found?.amount
    val firstName = charge?.name ?: line?.let { it.description.ifBlank { it.merchant } } ?: found?.merchant ?: ""

    val usual = book.openAccounts.firstOrNull { it.householdId == null }?.id
    var income by rememberTyped("income") { mutableStateOf(before != null && !before.isNegative) }
    var typed by rememberTyped("typed") { mutableStateOf(before?.abs()?.input(decimal).orEmpty()) }
    var name by rememberTyped("name") { mutableStateOf(firstName) }
    var categoryId by rememberTyped("categoryId") { mutableStateOf(charge?.categoryId ?: line?.categoryId ?: found?.categoryId) }
    var accountId by rememberTyped("accountId") { mutableStateOf(if (charge != null) charge.accountId else if (line != null) line.accountId.takeIf { id -> known.openAccounts.any { it.id == id } } else found?.accountId ?: usual) }
    var sharedWith by rememberTyped("sharedWith") { mutableStateOf(charge?.householdId?.takeIf { charge.shared } ?: line?.householdId?.takeIf { line.shared } ?: found?.householdId?.takeIf { found.shared }) }
    var setAside by rememberTyped("setAside") { mutableStateOf(charge?.setAside == true || charge?.provisionFrom != null) }
    var varies by rememberTyped("varies") { mutableStateOf(charge?.amountVaries ?: (found?.amountFixed == false)) }
    var schedule by rememberTyped("schedule", ScheduleSaver) { mutableStateOf(charge?.schedule ?: found?.schedule ?: Schedule(1, Schedule.Unit.MONTH, line?.date ?: LocalDate.now().toString())) }
    var since by rememberTyped("since") { mutableStateOf(Since.TODAY) }
    var sinceDay by rememberTyped("sinceDay") { mutableStateOf(LocalDate.now().toString()) }
    var picking by rememberTyped("picking") { mutableStateOf<Picking?>(null) }
    var deleting by rememberTyped("deleting") { mutableStateOf(false) }
    var history by rememberTyped("history") { mutableStateOf(false) }

    val account = book.account(accountId)
    // On an Account of another Member: neither it nor the sharing can change from here.
    val theirs = charge != null && accountId != null && account == null && charge.ownerUserId != known.me.id
    val currency = account?.currency ?: before?.currency ?: "CAD"
    val amount = Money.parse(typed, currency, decimal)?.takeIf { it.minor > 0 }
    // What was the User's alone inside a Household stays there, and its category is one of those.
    val inside = charge?.householdId ?: line?.householdId?.takeIf { !line.shared } ?: found?.householdId?.takeIf { !found.shared }
    val home = { of: Account?, shared: String? -> of?.householdId ?: shared ?: inside }
    val householdId = home(account, sharedWith)
    val signed = if (income) amount else amount?.let { -it }
    val changed = charge != null && signed != null && signed != charge.currentAmount
    // The server keeps the former amount only for a charge that has begun, in the same currency and direction, and leaves a price already planned at its date.
    val past = changed && charge!!.amount.currency == signed!!.currency && charge.amount.isNegative == signed.isNegative && LocalDate.parse(charge.schedule.start) < LocalDate.now()
    val planned = past && signed == charge!!.amount
    val asks = past && !planned
    val aside = setAside && !income
    // Typed on the web: it only holds for a charge that ends, and never starts after it.
    val provisionFrom = charge?.provisionFrom?.takeIf { aside && (schedule.end != null || schedule.count != null) && (schedule == charge.schedule || it <= schedule.start) }
    val input = {
        RecurringChargeInput(
            // Left as it is, a price that changes later is not lost: the API takes the last one planned.
            name.trim(), if (charge != null && !changed) charge.amount else signed!!, schedule, amountVaries = varies, setAside = aside, accountId = accountId, householdId = householdId,
            shared = sharedWith != null || account?.householdId != null, categoryId = categoryId, provisionFrom = provisionFrom, graceDays = charge?.graceDays ?: found?.graceDays, archived = charge?.archived,
            amountFrom = if (!asks || since == Since.TODAY) null else if (since == Since.START) schedule.start else sinceDay,
        )
    }
    val save = {
        act(if (charge != null) R.string.recurring_saved else R.string.recurring_created, then = navigator.closing()) { api ->
            when {
                charge != null -> api.recurring.updateRecurringCharge(charge.id, input())
                found != null -> api.recurring.acceptChargeSuggestion(found.accept(input()))
                else -> api.recurring.createRecurringCharge(input())
            }
        }
    }
    val dirty = rememberChanged(income, typed, name, categoryId, accountId, sharedWith, setAside, varies, schedule)
    FormPage(text(if (charge == null) R.string.recurring_new else R.string.recurring_edit), text(R.string.common_save), save, amount != null && name.isNotBlank(), act.busy, dirty) {
        Choice(listOf(false to text(R.string.tx_kind_spending), true to text(R.string.tx_kind_income)), income) { income = it }
        AmountField(typed, { typed = it }, currency, text(R.string.tx_field_amount), focused = before == null)
        OutlinedTextField(name, { name = it }, Modifier.fillMaxWidth(), label = { Text(text(R.string.recurring_field_name)) }, singleLine = true, shape = RoundedCornerShape(16.dp), keyboardOptions = KeyboardOptions(KeyboardCapitalization.Sentences))
        if (planned) Footnote(text(R.string.m_charge_planned))
        if (asks) Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            GroupTitle(text(R.string.recurring_amountFrom_legend))
            GroupCard {
                ListRow(text(R.string.recurring_amountFrom_today), onClick = { since = Since.TODAY }) { Chosen(since == Since.TODAY) }
                RowDivider()
                ListRow(text(R.string.recurring_amountFrom_date), subtitle = if (since == Since.DATE) shortDate(LocalDate.parse(sinceDay)) else null, onClick = { picking = Picking.SINCE }) { Chosen(since == Since.DATE) }
                RowDivider()
                ListRow(text(R.string.m_charge_sinceStart), subtitle = text(R.string.m_charge_sinceStartHint), onClick = { since = Since.START }) { Chosen(since == Since.START) }
            }
            Footnote(text(if (since == Since.START) R.string.recurring_amountFrom_startHint else R.string.recurring_amountFrom_hint))
        }
        GroupCard {
            PickRow(text(R.string.tx_field_category), book.category(categoryId)?.path ?: text(R.string.tx_noCategory)) { picking = Picking.CATEGORY }
            RowDivider()
            if (theirs) ListRow(text(R.string.tx_field_account)) { Value(text(R.string.tx_otherMemberAccount)) }
            else PickRow(text(R.string.tx_field_account), account?.name ?: text(R.string.recurring_noAccount)) { picking = Picking.ACCOUNT }
        }
        GroupCard {
            PickRow(text(R.string.m_charge_repeat), repeat(schedule)) { picking = Picking.REPEAT }
            RowDivider()
            PickRow(text(R.string.m_charge_day), day(schedule)) { picking = if (schedule.unit == Schedule.Unit.MONTH || schedule.unit == Schedule.Unit.YEAR) Picking.DAY else Picking.START }
            RowDivider()
            PickRow(text(R.string.recurring_field_ends), schedule.end?.let { shortDate(LocalDate.parse(it)) } ?: schedule.count?.let { text(R.string.recurring_rule_times, "count" to it) } ?: text(R.string.recurring_ends_never)) { picking = Picking.END }
        }
        GroupCard {
            if (!theirs && account?.householdId == null) for (household in book.shareable(sharedWith)) {
                ShareRow(household, sharedWith == household.id, leading = false) { on -> sharedWith = household.id.takeIf { on }; categoryId = known.sameCategory(categoryId, home(account, sharedWith)) }
                RowDivider()
            }
            SwitchRow(text(R.string.m_charge_varies), varies, subtitle = text(R.string.m_charge_variesHint)) { varies = it }
            if (!income) {
                RowDivider()
                SwitchRow(text(R.string.m_charge_setAside), setAside) { setAside = it }
            }
        }
        if (charge != null) {
            GroupCard {
                if (charge.shared && charge.householdId != null) {
                    ListRow(text(R.string.split_title), chevron = true, onClick = { navigator.open(Route.Split(charge.householdId!!, chargeId = charge.id)) })
                    RowDivider()
                }
                ListRow(text(if (charge.archived) R.string.recurring_unarchive else R.string.recurring_archive), onClick = {
                    act(if (charge.archived) R.string.recurring_unarchivedToast else R.string.recurring_archivedToast, then = navigator.closing()) { it.recurring.updateRecurringCharge(charge.id, charge.input().copy(archived = !charge.archived)) }
                })
                RowDivider()
                ListRow(text(R.string.history_title), chevron = true, onClick = { history = true })
            }
            DangerButton(text(R.string.recurring_delete)) { deleting = true }
        }
    }
    val close = { picking = null }
    when (picking) {
        Picking.CATEGORY -> CategorySheet(householdId, categoryId, close, income = income, removable = true) { categoryId = it }
        Picking.ACCOUNT -> AccountSheet(book.openAccounts, accountId, close, all = text(R.string.recurring_noAccount)) { picked ->
            if (picked?.householdId != account?.householdId) { if (picked?.householdId != null) sharedWith = null; categoryId = known.sameCategory(categoryId, home(picked, sharedWith)) }
            accountId = picked?.id
        }
        Picking.REPEAT -> RepeatSheet(schedule, close) { schedule = it }
        Picking.DAY -> ChoiceSheet(text(R.string.m_charge_day), close) {
            GroupCard {
                ListRow(text(R.string.m_charge_onDate), subtitle = day(schedule.copy(dayMode = Schedule.DayMode.FIXED)), chevron = true, onClick = { picking = Picking.START })
                RowDivider()
                ListRow(text(R.string.recurring_dayMode_last_day), onClick = { schedule = schedule.copy(dayMode = Schedule.DayMode.LAST_DAY); close() }) { Chosen(schedule.dayMode == Schedule.DayMode.LAST_DAY) }
                RowDivider()
                ListRow(text(R.string.recurring_dayMode_last_business_day), onClick = { schedule = schedule.copy(dayMode = Schedule.DayMode.LAST_BUSINESS_DAY); close() }) { Chosen(schedule.dayMode == Schedule.DayMode.LAST_BUSINESS_DAY) }
            }
        }
        Picking.START -> DateDialog(LocalDate.parse(schedule.start), close) { schedule = schedule.copy(start = it.toString(), dayMode = Schedule.DayMode.FIXED) }
        Picking.END -> ChoiceSheet(text(R.string.recurring_field_ends), close) {
            var times by rememberSaveable { mutableStateOf(schedule.count?.toString().orEmpty()) }
            GroupCard {
                ListRow(text(R.string.recurring_ends_never), onClick = { schedule = schedule.copy(end = null, count = null); close() }) { Chosen(schedule.end == null && schedule.count == null) }
                RowDivider()
                ListRow(text(R.string.recurring_ends_date), chevron = true, onClick = { picking = Picking.UNTIL })
                RowDivider()
                ListRow(text(R.string.recurring_ends_count)) { Number(times) { typedTimes -> times = typedTimes; typedTimes.toIntOrNull()?.takeIf { it in 1..100_000 }?.let { schedule = schedule.copy(end = null, count = it) } } }
            }
        }
        Picking.SINCE -> DateDialog(LocalDate.parse(sinceDay), close) { sinceDay = it.toString(); since = Since.DATE }
        Picking.UNTIL -> DateDialog(schedule.end?.let(LocalDate::parse) ?: LocalDate.parse(schedule.start).plusYears(1), close) { schedule = schedule.copy(end = it.toString(), count = null) }
        null -> {}
    }
    if (deleting && charge != null) Confirm(charge.name, text(R.string.recurring_confirmDelete), text(R.string.recurring_delete), { deleting = false }) {
        act(R.string.recurring_deleted, then = navigator.closing()) { it.recurring.deleteRecurringCharge(charge.id) }
    }
    if (history && charge != null) HistorySheet("charge/${charge.id}", { history = false }) { it.recurring.getRecurringChargeHistory(charge.id) }
}

private operator fun Origin.component1() = charge
private operator fun Origin.component2() = line
private operator fun Origin.component3() = suggestion

/** The charge as it is, to send back with one thing changed. */
fun RecurringCharge.input() = RecurringChargeInput(name, amount, schedule, amountVaries, setAside, accountId = accountId, householdId = householdId, shared = shared, categoryId = categoryId, provisionFrom = provisionFrom, graceDays = graceDays, archived = archived)

@Composable
fun Chosen(on: Boolean) {
    if (on) Icon(painterResource(R.drawable.ic_check), text(R.string.m_chosen), tint = MaterialTheme.colorScheme.primary)
}

@Composable
private fun Number(value: String, onChange: (String) -> Unit) =
    OutlinedTextField(value, { onChange(it.filter(Char::isDigit).take(6)) }, Modifier.width(96.dp), singleLine = true, shape = RoundedCornerShape(12.dp), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number))

/** "Tous les mois", without the day. */
@Composable
private fun repeat(schedule: Schedule): String = schedule.copy(end = null, count = null).text().substringBefore(',')

@Composable
private fun day(schedule: Schedule): String = when {
    schedule.dayMode == Schedule.DayMode.LAST_DAY -> text(R.string.recurring_dayMode_last_day)
    schedule.dayMode == Schedule.DayMode.LAST_BUSINESS_DAY -> text(R.string.recurring_dayMode_last_business_day)
    schedule.unit == Schedule.Unit.MONTH -> text(R.string.m_charge_onThe, "day" to LocalDate.parse(schedule.start).dayOfMonth)
    else -> shortDate(LocalDate.parse(schedule.start))
}

private val COMMON = listOf(1 to Schedule.Unit.WEEK, 2 to Schedule.Unit.WEEK, 1 to Schedule.Unit.MONTH, 3 to Schedule.Unit.MONTH, 6 to Schedule.Unit.MONTH, 1 to Schedule.Unit.YEAR)

/** The usual paces in one tap, any other one below. */
@Composable
fun RepeatSheet(schedule: Schedule, onClose: () -> Unit, onPick: (Schedule) -> Unit) = ChoiceSheet(text(R.string.m_charge_repeat), onClose) {
    fun with(every: Int, unit: Schedule.Unit) = schedule.copy(every = every, unit = unit, dayMode = if (unit == Schedule.Unit.MONTH || unit == Schedule.Unit.YEAR) schedule.dayMode else Schedule.DayMode.FIXED)
    var every by rememberSaveable { mutableStateOf(schedule.every.toString()) }
    GroupCard {
        COMMON.forEachIndexed { index, (count, unit) ->
            if (index > 0) RowDivider()
            ListRow(repeat(with(count, unit)), onClick = { onPick(with(count, unit)); onClose() }) { Chosen(schedule.every == count && schedule.unit == unit) }
        }
    }
    GroupCard {
        Row(Modifier.padding(16.dp), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
            Text(text(R.string.recurring_field_every), Modifier.weight(1f))
            Number(every) { typed -> every = typed; typed.toIntOrNull()?.takeIf { it in 1..1000 }?.let { onPick(with(it, schedule.unit)) } }
        }
        val count = every.toIntOrNull() ?: 1
        Choice(
            listOf(Schedule.Unit.DAY to R.string.recurring_unit_day, Schedule.Unit.WEEK to R.string.recurring_unit_week, Schedule.Unit.MONTH to R.string.recurring_unit_month, Schedule.Unit.YEAR to R.string.recurring_unit_year).map { (unit, label) -> unit to text(label, "every" to count) },
            schedule.unit, Modifier.padding(start = 16.dp, end = 16.dp, bottom = 16.dp),
        ) { onPick(with(count.coerceIn(1, 1000), it)) }
    }
}
