package com.brebond.budgestify.ui.budget

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.AcceptChargeSuggestionInput
import com.brebond.budgestify.api.models.ChargeSuggestion
import com.brebond.budgestify.api.models.DismissChargeSuggestionInput
import com.brebond.budgestify.api.models.RecurringCharge
import com.brebond.budgestify.api.models.RecurringChargeInput
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.byName
import com.brebond.budgestify.ui.components.ActionIcon
import com.brebond.budgestify.ui.components.Amount
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.GroupTitle
import com.brebond.budgestify.ui.components.IconTile
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.Message
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.SwitchRow
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import com.brebond.budgestify.ui.transactions.GoodOrChange
import java.time.LocalDate

private class ChargesData(val charges: List<RecurringCharge>, val suggestions: Int)

@Composable
fun ChargesScreen() {
    val navigator = LocalNavigator.current
    val act = rememberAct()
    var archived by rememberSaveable { mutableStateOf(false) }
    var changed by rememberSaveable { mutableStateOf<String?>(null) }
    val data = load("charges") { ChargesData(it.recurring.listRecurringCharges(includeArchived = true).byName { charge -> charge.name }, it.recurring.listChargeSuggestions().size) }
    LoadedPage(text(R.string.recurring_title), data, actions = { ActionIcon(R.drawable.ic_add, text(R.string.recurring_new)) { navigator.open(Route.EditCharge()) } }) { (charges, suggestions) ->
        if (suggestions > 0) block("suggestions") {
            GroupCard(color = MaterialTheme.colorScheme.primaryContainer) {
                ListRow(text(R.string.m_charges_suggestions, "count" to suggestions), subtitle = text(R.string.m_charges_spotted), chevron = true, titleColor = MaterialTheme.colorScheme.onPrimaryContainer,
                    leading = { IconTile(com.brebond.budgestify.ui.Look(R.drawable.ic_auto_awesome, Hue.GREEN)) }, onClick = { navigator.open(Route.ChargeSuggestions) })
            }
        }
        val shown = charges.filter { archived || !it.archived }
        if (shown.isEmpty()) block("none") { Message(R.drawable.ic_event_repeat, Hue.GREEN, text(R.string.recurring_empty), text(R.string.m_charges_none), text(R.string.recurring_new), { navigator.open(Route.EditCharge()) }) }
        val (income, spending) = shown.partition { !it.currentAmount.isNegative }
        for ((title, lines) in listOf(R.string.m_charges_spending to spending, R.string.m_tx_income to income)) if (lines.isNotEmpty()) block(title) {
            Column {
                GroupTitle(text(title))
                Rows(lines) { charge ->
                    val price = charge.priceChange
                    val about = when {
                        price != null -> text(R.string.recurring_price_now, "amount" to price.amount.text())
                        charge.archived -> text(R.string.recurring_archived)
                        charge.monthlySetAside != null -> text(R.string.recurring_setAside_monthly, "amount" to charge.monthlySetAside!!.abs().text())
                        charge.shared -> "${charge.schedule.text()} · ${text(R.string.tx_shared)}"
                        else -> charge.schedule.text()
                    }
                    ListRow(
                        charge.name, subtitle = about, chevron = true, leading = { IconTile(book.look(charge.categoryId)) },
                        subtitleColor = if (price != null) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                        onClick = { if (price != null) changed = charge.id else navigator.open(Route.EditCharge(charge.id)) },
                    ) { Amount(charge.currentAmount, plus = true) }
                }
            }
        }
        if (charges.any { it.archived }) block("archived") { GroupCard { SwitchRow(text(R.string.recurring_showArchived), archived) { archived = it } } }
    }
    val charge = data.state.value?.charges?.firstOrNull { it.id == changed }
    val price = charge?.priceChange
    if (charge != null && price != null) ChoiceSheet(charge.name, { changed = null }) {
        Footnote(text(R.string.recurring_price_changed, "now" to price.amount.text(), "before" to charge.currentAmount.text(), "date" to shortDate(LocalDate.parse(price.since))))
        GroupCard {
            ListRow(text(R.string.recurring_price_update), onClick = { changed = null; act(R.string.recurring_saved) { it.recurring.acceptPriceChange(charge.id) } })
            RowDivider()
            ListRow(text(R.string.recurring_price_ignore), onClick = { changed = null; act(R.string.recurring_price_ignored) { it.recurring.ignorePriceChange(charge.id) } })
            RowDivider()
            ListRow(text(R.string.accounts_edit), chevron = true, onClick = { changed = null; navigator.open(Route.EditCharge(charge.id)) })
        }
    }
}

private operator fun ChargesData.component1() = charges
private operator fun ChargesData.component2() = suggestions

/** Merchants that come back at a regular pace: one tap makes a Recurring charge of them. */
@Composable
fun ChargeSuggestionsScreen() {
    val navigator = LocalNavigator.current
    val act = rememberAct()
    val data = load("charge-suggestions") { it.recurring.listChargeSuggestions() }
    LoadedPage(text(R.string.due_suggestions), data) { suggestions ->
        if (suggestions.isEmpty()) block("none") { Message(R.drawable.ic_auto_awesome, Hue.GREEN, text(R.string.m_suggestions_none), text(R.string.m_suggestions_noneBody)) }
        else block("why", gap = false) { Footnote(text(R.string.recurring_suggested_hint), Modifier.padding(bottom = 8.dp)) }
        for (found in suggestions) block(found.key) {
            GroupCard {
                ListRow(
                    found.merchant, leading = { IconTile(book.look(found.categoryId)) },
                    subtitle = if (found.amountFixed) found.schedule.text() else "${found.schedule.text()} · ${text(R.string.m_suggestions_varies)}",
                ) { Amount(found.amount, plus = true) }
                Column(Modifier.padding(start = 16.dp, end = 16.dp, bottom = 16.dp), Arrangement.spacedBy(4.dp)) {
                    GoodOrChange({ act(R.string.recurring_suggested_accepted) { it.recurring.acceptChargeSuggestion(found.accept()) } }, !act.busy, text(R.string.recurring_suggested_ignore)) {
                        act(R.string.m_suggestions_ignored) { it.recurring.dismissChargeSuggestion(DismissChargeSuggestionInput(found.scope, found.merchantKey, DismissChargeSuggestionInput.Sign.valueOf(found.sign.name), found.accountId)) }
                    }
                }
                RowDivider()
                ListRow(text(R.string.m_suggestions_change), chevron = true, onClick = { navigator.open(Route.EditCharge(suggestion = found.key)) })
            }
        }
    }
}

val ChargeSuggestion.key get() = "$scope/$merchantKey/$sign/$accountId"

/** The charge as proposed, its past Transactions settled with it. */
fun ChargeSuggestion.input() = RecurringChargeInput(merchant, amount, schedule, amountVaries = !amountFixed, accountId = accountId, householdId = householdId, shared = shared, categoryId = categoryId, graceDays = graceDays)

fun ChargeSuggestion.accept(charge: RecurringChargeInput = input()) =
    AcceptChargeSuggestionInput(scope, merchantKey, AcceptChargeSuggestionInput.Sign.valueOf(sign.name), accountId, charge, matchPast = pastLines > 0, createRule = charge.categoryId != null && (charge.householdId == null || charge.shared == true))
