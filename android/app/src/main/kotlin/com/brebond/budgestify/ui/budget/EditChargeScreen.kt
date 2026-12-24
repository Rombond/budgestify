package com.brebond.budgestify.ui.budget

import com.brebond.budgestify.ui.dayNow
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardCapitalization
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
import com.brebond.budgestify.ui.components.CurrencySheet
import com.brebond.budgestify.ui.components.DateDialog
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.FormPage
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.GroupTitle
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.PickRow
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.SwitchRow
import com.brebond.budgestify.ui.components.Value
import com.brebond.budgestify.ui.components.currencyName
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
import com.brebond.budgestify.ui.transactions.ShareRow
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

private enum class Picking { CATEGORY, ACCOUNT, CURRENCY, SINCE, PROVISION, GRACE }

/** The first day of a new amount. */
private enum class Since { TODAY, DATE, START }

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
    var schedule by rememberTyped("schedule", ScheduleSaver) { mutableStateOf(charge?.schedule ?: found?.input()?.schedule ?: Schedule(1, Schedule.Unit.MONTH, line?.date ?: dayNow().toString())) }
    var since by rememberTyped("since") { mutableStateOf(Since.TODAY) }
    var sinceDay by rememberTyped("sinceDay") { mutableStateOf(dayNow().toString()) }
    // What counts when no Account says it.
    var ownCurrency by rememberTyped("ownCurrency") { mutableStateOf(before?.currency) }
    var graceDays by rememberTyped("graceDays") { mutableIntStateOf(charge?.graceDays ?: found?.graceDays ?: 3) }
    var provisionFrom by rememberTyped("provisionFrom") { mutableStateOf(charge?.provisionFrom) }
    var matchPast by rememberTyped("matchPast") { mutableStateOf(found != null && found.pastLines > 0) }
    var createRule by rememberTyped("createRule") { mutableStateOf(false) }
    var picking by rememberTyped("picking") { mutableStateOf<Picking?>(null) }

    val account = book.account(accountId)
    // On an Account of another Member: neither it nor the sharing can change from here.
    val theirs = charge != null && accountId != null && account == null && charge.ownerUserId != known.me.id
    val currency = account?.currency ?: ownCurrency ?: book.household(sharedWith)?.referenceCurrency ?: book.currency
    val amount = Money.parse(typed, currency, decimal)?.takeIf { it.minor > 0 }
    // What was the User's alone inside a Household stays there, and its category is one of those.
    val inside = charge?.householdId ?: line?.householdId?.takeIf { !line.shared } ?: found?.householdId?.takeIf { !found.shared }
    val home = { of: Account?, shared: String? -> of?.householdId ?: shared ?: inside }
    val householdId = home(account, sharedWith)
    val signed = if (income) amount else amount?.let { -it }
    val changed = charge != null && signed != null && signed != charge.currentAmount
    // The server keeps the former amount only for a charge that has begun, in the same currency and direction, and leaves a price already planned at its date.
    val replaced = changed && (charge!!.amount.currency != signed!!.currency || charge.amount.isNegative != signed.isNegative)
    val past = changed && !replaced && LocalDate.parse(charge!!.schedule.start) < dayNow()
    val planned = past && signed == charge!!.amount
    val asks = past && !planned
    val aside = setAside && !income
    // Only what ends has a date to start putting aside from.
    val ends = schedule.end != null || schedule.count != null
    // The User's own charge in a Household's set of categories has no set of rules.
    val canCreateRule = categoryId != null && (sharedWith != null || account?.householdId != null || inside == null)
    val input = {
        RecurringChargeInput(
            // Left as it is, a price that changes later is not lost: the API takes the last one planned.
            name.trim(), if (charge != null && !changed) charge.amount else signed!!, schedule, amountVaries = varies, setAside = aside, accountId = accountId, householdId = householdId,
            shared = sharedWith != null || account?.householdId != null, categoryId = categoryId, provisionFrom = provisionFrom.takeIf { aside && ends }, graceDays = graceDays, archived = charge?.archived,
            amountFrom = if (!asks || since == Since.TODAY) null else if (since == Since.START) schedule.start else sinceDay,
        )
    }
    val save = {
        if (found != null) act.accept(found.accept(input(), matchPast, createRule && canCreateRule), navigator.closing())
        else act(if (charge != null) R.string.recurring_saved else R.string.recurring_created, then = navigator.closing()) { api ->
            if (charge != null) api.recurring.updateRecurringCharge(charge.id, input()) else api.recurring.createRecurringCharge(input())
        }
    }
    val dirty = rememberChanged(income, typed, name, categoryId, accountId, sharedWith, setAside, varies, schedule, ownCurrency, graceDays, provisionFrom, matchPast, createRule)
    FormPage(text(if (charge == null) R.string.recurring_new else R.string.recurring_edit), text(R.string.common_save), save, amount != null && name.isNotBlank() && schedule.isValid, act.busy, dirty) {
        Choice(listOf(false to text(R.string.tx_kind_spending), true to text(R.string.tx_kind_income)), income) { income = it }
        AmountField(typed, { typed = it }, currency, text(R.string.tx_field_amount), focused = before == null)
        OutlinedTextField(name, { name = it }, Modifier.fillMaxWidth(), label = { Text(text(R.string.recurring_field_name)) }, singleLine = true, shape = RoundedCornerShape(16.dp), keyboardOptions = KeyboardOptions(KeyboardCapitalization.Sentences))
        if (replaced) Footnote(text(R.string.m_charge_replacedHint))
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
            if (accountId == null) {
                RowDivider()
                PickRow(text(R.string.recurring_field_currency), currencyName(currency, locale())) { picking = Picking.CURRENCY }
            }
        }
        if (found != null) Suggested(found, matchPast, { on -> matchPast = on; schedule = schedule.copy(start = if (on) found.schedule.start else found.nextStart) }, createRule, canCreateRule) { createRule = it }
        ScheduleFields(schedule) { picked ->
            // Nothing is put aside after the first payment.
            if (provisionFrom.let { it != null && it > picked.start } && picked.start != schedule.start) provisionFrom = picked.start
            schedule = picked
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
            if (aside && ends) {
                RowDivider()
                SwitchRow(text(R.string.m_charge_provision), provisionFrom != null, subtitle = text(R.string.recurring_field_provisionFromHint)) { on -> provisionFrom = if (on) LocalDate.parse(schedule.start).minusMonths(3).toString() else null }
                provisionFrom?.let {
                    RowDivider()
                    PickRow(text(R.string.m_charge_provisionFrom), shortDate(LocalDate.parse(it))) { picking = Picking.PROVISION }
                }
            }
        }
        Column {
            GroupCard { PickRow(text(R.string.m_charge_grace), text(R.string.m_charge_graceDays, "count" to graceDays)) { picking = Picking.GRACE } }
            Footnote(text(R.string.recurring_field_graceHint))
        }
    }
    val close = { picking = null }
    when (picking) {
        Picking.CATEGORY -> CategorySheet(householdId, categoryId, close, income = income, removable = true) { categoryId = it }
        Picking.ACCOUNT -> AccountSheet(book.openAccounts, accountId, close, all = text(R.string.recurring_noAccount)) { picked ->
            if (picked?.householdId != account?.householdId) { if (picked?.householdId != null) sharedWith = null; categoryId = known.sameCategory(categoryId, home(picked, sharedWith)) }
            accountId = picked?.id
        }
        Picking.CURRENCY -> CurrencySheet(currency, close) { ownCurrency = it }
        Picking.SINCE -> DateDialog(LocalDate.parse(sinceDay), close) { sinceDay = it.toString(); since = Since.DATE }
        Picking.PROVISION -> DateDialog(LocalDate.parse(provisionFrom ?: schedule.start), close) { provisionFrom = minOf(it.toString(), schedule.start) }
        Picking.GRACE -> ChoiceSheet(text(R.string.m_charge_grace), close) {
            var days by rememberSaveable { mutableStateOf(graceDays.toString()) }
            GroupCard { ListRow(text(R.string.recurring_field_graceDays)) { Number(days, text(R.string.recurring_field_graceDays)) { typed -> days = typed; typed.toIntOrNull()?.takeIf { it in 0..90 }?.let { graceDays = it } } } }
            Footnote(text(R.string.recurring_field_graceHint))
        }
        null -> {}
    }
}

/** What to do with the lines a suggestion was found in. Without them, the charge starts with what comes next. */
@Composable
private fun Suggested(found: ChargeSuggestion, matchPast: Boolean, onMatch: (Boolean) -> Unit, createRule: Boolean, canCreateRule: Boolean, onRule: (Boolean) -> Unit) {
    if (found.pastLines == 0 && !canCreateRule) return
    Column {
        GroupCard {
            if (found.pastLines > 0) SwitchRow(text(R.string.recurring_suggested_matchPast, "count" to found.pastLines), matchPast, onChange = onMatch)
            if (found.pastLines > 0 && canCreateRule) RowDivider()
            if (canCreateRule) SwitchRow(text(R.string.recurring_suggested_createRule), createRule, onChange = onRule)
        }
        if (!matchPast) Footnote(text(R.string.recurring_suggested_startHint))
    }
}

private operator fun Origin.component1() = charge
private operator fun Origin.component2() = line
private operator fun Origin.component3() = suggestion

/** The charge as it is, to send back with one thing changed. */
fun RecurringCharge.input() = RecurringChargeInput(name, amount, schedule, amountVaries, setAside, accountId = accountId, householdId = householdId, shared = shared, categoryId = categoryId, provisionFrom = provisionFrom, graceDays = graceDays, archived = archived)
