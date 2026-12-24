package com.brebond.budgestify.ui.household

import com.brebond.budgestify.ui.dayNow
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.ForcedFxRateInput
import com.brebond.budgestify.api.models.FxRate
import com.brebond.budgestify.api.models.Household
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.canManage
import com.brebond.budgestify.ui.components.ActionIcon
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.CurrencySheet
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.MainButton
import com.brebond.budgestify.ui.components.PickRow
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.components.currencyName
import com.brebond.budgestify.ui.decimalSeparator
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.number
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import java.math.BigDecimal
import java.math.MathContext
import java.time.LocalDate
import java.time.temporal.ChronoUnit

/** What is open: the rate of a currency, or a new one with an empty name. */
private const val NEW = ""

/** What converts the other currencies into the Household's Reference currency. Its admins can force a rate. */
@Composable
fun RatesScreen(householdId: String) {
    val rates = load("rates/$householdId") { it.ledger.listHouseholdFxRates(householdId) }
    val admin = LocalBook.current.state.value?.canManage(householdId) == true
    var opened by rememberSaveable { mutableStateOf<String?>(null) }
    LoadedPage(text(R.string.fx_title), rates, actions = { if (admin) ActionIcon(R.drawable.ic_add, text(R.string.fx_other_title)) { opened = NEW } }) { all ->
        block("rates") {
            Column {
                if (all.isEmpty()) Footnote(text(R.string.fx_empty))
                else Rows(all, inset = 16.dp) { rate ->
                    val wrong = rate.rate == null || rate.staleDays() != null
                    LongRow(rate.title(), rate.about(), if (wrong) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant, chevron = admin, onClick = if (admin) ({ opened = rate.currency }) else null)
                }
                book.household(householdId)?.let { Footnote(text(R.string.fx_description, "currency" to it.referenceCurrency, "household" to it.name)) }
            }
        }
    }
    val household = LocalBook.current.state.value?.household(householdId) ?: return
    val all = rates.state.value ?: return
    opened?.let { currency -> RateSheet(household, all.firstOrNull { it.currency == currency }) { opened = null } }
}

@Composable
private fun FxRate.title(): String {
    val rate = rate ?: return currency
    // An automatic one without its ten decimals, a forced one as it was typed.
    return text(R.string.fx_rate, "currency" to currency, "rate" to number(if (forced) rate else BigDecimal(rate).round(MathContext(6)).toPlainString()), "reference" to reference)
}

@Composable
private fun FxRate.about(): String {
    staleDays()?.let { return text(R.string.fx_stale, "days" to it) }
    val day = date?.let { shortDate(LocalDate.parse(it)) }.orEmpty()
    return when {
        rate == null -> text(R.string.fx_none, "currency" to currency)
        forced -> text(R.string.fx_source_manual)
        source == FxRate.Source.BOC -> text(R.string.fx_source_boc, "date" to day)
        source == FxRate.Source.ECB -> text(R.string.fx_source_ecb, "date" to day)
        else -> text(R.string.fx_source_cross, "date" to day)
    }
}

/** Banks publish a rate each working day: past four days something is wrong. */
private fun FxRate.staleDays(): Long? = if (forced) null else date?.let { ChronoUnit.DAYS.between(LocalDate.parse(it), dayNow()) }?.takeIf { it > 4 }

/** Forces the rate of a currency for every date, or goes back to the automatic one. */
@Composable
private fun RateSheet(household: Household, rate: FxRate?, onClose: () -> Unit) {
    val act = rememberAct()
    val decimal = decimalSeparator(locale())
    var currency by rememberSaveable { mutableStateOf(rate?.currency) }
    var typed by rememberSaveable { mutableStateOf(rate?.rate?.takeIf { rate.forced }?.replace('.', decimal).orEmpty()) }
    var picking by rememberSaveable { mutableStateOf(false) }
    val value = typed.replace(',', '.').takeIf { RATE.matches(it) && BigDecimal(it).signum() > 0 }
    ChoiceSheet(text(R.string.fx_force), onClose) {
        if (rate == null) GroupCard { PickRow(text(R.string.accounts_field_currency), currency?.let { currencyName(it, locale()) } ?: text(R.string.settlements_field_pick)) { picking = true } }
        currency?.let { code ->
            OutlinedTextField(
                typed, { typed = it.filter { char -> char.isDigit() || char == ',' || char == '.' }.take(30) }, Modifier.fillMaxWidth(), label = { Text(text(R.string.fx_field_rate, "currency" to code)) },
                prefix = { Text("1 $code = ") }, suffix = { Text(household.referenceCurrency) }, isError = typed.isNotEmpty() && value == null,
                supportingText = if (typed.isNotEmpty() && value == null) ({ Text(text(R.string.fx_error_rate)) }) else null,
                singleLine = true, shape = RoundedCornerShape(16.dp), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
            )
        }
        Footnote(text(R.string.m_fx_forceHint))
        MainButton(text(R.string.fx_save), { act(R.string.fx_saved, then = onClose) { it.ledger.putForcedFxRate(household.id, currency!!, ForcedFxRateInput(value!!)) } }, enabled = value != null && currency != null && currency != household.referenceCurrency && !act.busy)
        if (rate?.forced == true) TextButton({ act(R.string.fx_cleared, then = onClose) { it.ledger.deleteForcedFxRate(household.id, rate.currency) } }, Modifier.fillMaxWidth().heightIn(min = 48.dp), !act.busy) { Text(text(R.string.fx_clear)) }
    }
    if (picking) CurrencySheet(currency, { picking = false }) { currency = it }
}

/** As the server takes it. */
private val RATE = Regex("[0-9]+(\\.[0-9]+)?")
