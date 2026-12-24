package com.brebond.budgestify.ui.wealth

import com.brebond.budgestify.ui.dayNow
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.AccountType
import com.brebond.budgestify.api.models.Operation
import com.brebond.budgestify.api.models.OperationInput
import com.brebond.budgestify.api.models.OperationKind
import com.brebond.budgestify.api.models.Security
import com.brebond.budgestify.api.models.SecurityInput
import com.brebond.budgestify.api.models.SecurityKind
import com.brebond.budgestify.api.models.Valuation
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.budget.Chosen
import com.brebond.budgestify.ui.components.AccountSheet
import com.brebond.budgestify.ui.components.Choice
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.Confirm
import com.brebond.budgestify.ui.components.CurrencySheet
import com.brebond.budgestify.ui.components.DateDialog
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.FormPage
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.MainButton
import com.brebond.budgestify.ui.components.PickRow
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.Value
import com.brebond.budgestify.ui.components.currencyName
import com.brebond.budgestify.ui.dayShort
import com.brebond.budgestify.ui.decimalSeparator
import com.brebond.budgestify.ui.explanation
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.rememberChanged
import com.brebond.budgestify.ui.rememberDone
import com.brebond.budgestify.ui.rememberTyped
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.transactions.DangerButton
import java.math.BigDecimal
import kotlinx.serialization.json.Json
import java.time.LocalDate

private val OPERATIONS = listOf(OperationKind.BUY, OperationKind.SELL, OperationKind.DIVIDEND, OperationKind.CONTRIBUTION, OperationKind.WITHDRAWAL, OperationKind.INTEREST, OperationKind.FEE, OperationKind.SPLIT)

/** Those that change what is held: refused on an Account whose holdings come from the bank. */
private val MOVES = setOf(OperationKind.BUY, OperationKind.SELL, OperationKind.SPLIT)

private enum class Pick { KIND, ACCOUNT, SECURITY, DATE }

private val SecuritySaver = Saver<Security?, String>({ it?.let { security -> Json.encodeToString(security) } }, { Json.decodeFromString<Security>(it) })

/** A quantity or a price typed "1 234,5", "12," or ",5", as the API wants it: digits and a point. */
private fun decimalText(typed: String): String? {
    var text = typed.filterNot(Char::isWhitespace)
    // With both separators the last one is the decimal one.
    if ('.' in text && ',' in text) text = text.replace(if (text.last { it == '.' || it == ',' } == ',') "." else ",", "")
    text = text.replace(',', '.').removeSuffix(".")
    if (text.startsWith('.')) text = "0$text"
    return text.takeIf { it.matches(Regex("\\d{1,15}(\\.\\d{1,12})?")) && it.any { digit -> digit in '1'..'9' } }?.let { BigDecimal(it).toPlainString() }
}

/** Something done on an investment Account: a purchase, a sale, a contribution… */
@Composable
fun NewOperationScreen(route: Route.NewOperation) {
    if (LocalBook.current.state.value == null) return
    if (route.operationId == null || route.accountId == null) return OperationForm(route, null)
    val state = load("operation/${route.operationId}") { api -> listOfNotNull(api.portfolio.listOperations(route.accountId).firstOrNull { it.id == route.operationId }) }.state
    val before = state.value?.firstOrNull()
    if (before != null) return OperationForm(route, before)
    // Deleted meanwhile, or not read yet.
    FormPage(text(R.string.invest_op_edit), text(R.string.common_save), {}, enabled = false, busy = state.loading, dirty = false) { state.error?.let { Footnote(text(it.explanation())) } }
}

private fun String?.typed(decimal: Char) = this?.let { BigDecimal(it).stripTrailingZeros().toPlainString().replace('.', decimal) }.orEmpty()

@Composable
private fun OperationForm(route: Route.NewOperation, before: Operation?) {
    val navigator = LocalNavigator.current
    val act = rememberAct()
    val decimal = decimalSeparator(locale())
    val accounts = book.openAccounts.filter { it.type == AccountType.INVESTMENT }
    val usual = accounts.firstOrNull { it.id == route.accountId } ?: accounts.firstOrNull()
    var picked by rememberTyped("kind") { mutableStateOf(before?.kind) }
    var accountId by rememberTyped("accountId") { mutableStateOf(before?.accountId ?: usual?.id) }
    val fed = load("fed/$accountId") { api -> accountId?.let { api.portfolio.getAccountPortfolio(it).positionsSource } == Valuation.PositionsSource.CONNECTOR }.state.value == true
    val offered = OPERATIONS.filter { !fed || it !in MOVES || it == before?.kind }
    val kind = picked?.takeIf { it in offered } ?: offered.first()
    var chosen by rememberTyped("chosen", SecuritySaver) { mutableStateOf(before?.security) }
    var day by rememberTyped("day") { mutableStateOf(before?.date ?: dayNow().toString()) }
    val firstQuantity = before?.quantity.typed(decimal)
    val firstPrice = before?.price.typed(decimal)
    val firstAmount = before?.amount?.abs()?.input(decimal).orEmpty()
    var quantity by rememberTyped("quantity") { mutableStateOf(firstQuantity) }
    var price by rememberTyped("price") { mutableStateOf(firstPrice) }
    var amount by rememberTyped("amount") { mutableStateOf(firstAmount) }
    val firstFees = before?.fees?.takeIf { it.minor != 0L }?.input(decimal).orEmpty()
    var fees by rememberTyped("fees") { mutableStateOf(firstFees) }
    var deleting by remember { mutableStateOf(false) }
    var picking by rememberTyped("picking") { mutableStateOf<Pick?>(null) }
    val given = if (route.securityId == null || before != null) null else load("holding-for/$route") { it.portfolio.getHolding(route.securityId, accountId = route.accountId).security }.state.value
    val security = chosen ?: given

    val trade = kind == OperationKind.BUY || kind == OperationKind.SELL
    val split = kind == OperationKind.SPLIT
    val withSecurity = kind != OperationKind.CONTRIBUTION && kind != OperationKind.WITHDRAWAL
    val needsSecurity = trade || split || kind == OperationKind.DIVIDEND
    val currency = security?.currency?.takeIf { withSecurity } ?: book.account(accountId)?.currency ?: "CAD"
    val units = decimalText(quantity)
    val each = decimalText(price)
    val total = Money.parse(amount, currency, decimal)?.takeIf { it.minor > 0 }
    val cost = if (fees.isBlank()) null else Money.parse(fees, currency, decimal)?.takeIf { it.minor >= 0 }
    val valid = accountId != null && (!needsSecurity || security != null) && (if (trade) units != null && each != null && (fees.isBlank() || cost != null) else if (split) units != null else total != null)
    val save = {
        val input = OperationInput(kind, day, security?.id?.takeIf { withSecurity }, units.takeIf { trade || split }, each.takeIf { trade }, total.takeIf { !trade && !split }, cost.takeIf { trade })
        // With its last Operation given to another, nothing of the Security under the form is held any more.
        val gone = route.last && input.securityId != before?.securityId
        act(R.string.m_op_saved, then = navigator.closing(if (gone) 1 else 0), conflict = R.string.invest_error_oversell) { if (before == null) it.portfolio.createOperation(accountId!!, input) else it.portfolio.updateOperation(before.accountId, before.id, input) }
    }
    FormPage(text(if (before == null) R.string.m_op_new else R.string.invest_op_edit), text(R.string.common_save), save, valid, act.busy, rememberChanged(picked, accountId, chosen?.id, day, quantity, price, amount, fees)) {
        if (before == null && accounts.isEmpty()) return@FormPage Footnote(text(R.string.m_portfolio_none))
        GroupCard {
            PickRow(text(R.string.accounts_field_type), kind.label()) { picking = Pick.KIND }
            RowDivider()
            if (before == null) PickRow(text(R.string.tx_field_account), book.account(accountId)?.name ?: "—") { picking = Pick.ACCOUNT }
            else ListRow(text(R.string.tx_field_account)) { Value(book.account(accountId)?.name ?: "—") }
            if (withSecurity) {
                RowDivider()
                PickRow(text(R.string.m_op_security), security?.symbol ?: text(if (needsSecurity) R.string.m_op_choose else R.string.m_op_noSecurity)) { picking = Pick.SECURITY }
            }
            RowDivider()
            PickRow(text(R.string.tx_field_date), dayShort(LocalDate.parse(day))) { picking = Pick.DATE }
        }
        if (fed) Footnote(text(R.string.invest_source_note))
        if (trade || split) Figure(quantity, text(if (split) R.string.m_op_ratio else R.string.m_holding_quantity)) { quantity = it }
        if (trade) {
            Figure(price, "${text(R.string.holding_unitPrice)} ($currency)") { price = it }
            Figure(fees, "${text(R.string.m_op_fees)} ($currency)") { fees = it }
        }
        if (!trade && !split) Figure(amount, "${text(R.string.tx_field_amount)} ($currency)") { amount = it }
        if (before != null) DangerButton(text(R.string.budget_scenario_delete)) { deleting = true }
    }
    if (deleting && before != null) Confirm(text(R.string.m_op_delete), text(R.string.m_op_deleteBody), text(R.string.budget_scenario_delete), { deleting = false }) {
        act(R.string.m_op_deleted, then = navigator.closing(if (route.last) 1 else 0), conflict = R.string.invest_error_oversell) { it.portfolio.deleteOperation(before.accountId, before.id) }
    }
    val close = { picking = null }
    when (picking) {
        Pick.KIND -> ChoiceSheet(text(R.string.accounts_field_type), close) { Rows(offered, inset = 16.dp) { choice -> ListRow(choice.label(), onClick = { picked = choice; close() }) { Chosen(kind == choice) } } }
        Pick.ACCOUNT -> AccountSheet(accounts, accountId, close) { accountId = it?.id }
        Pick.SECURITY -> SecuritySheet(book.account(accountId)?.currency ?: currency, close) { chosen = it }
        Pick.DATE -> DateDialog(LocalDate.parse(day), close) { day = minOf(it, dayNow()).toString() }
        null -> {}
    }
}

@Composable
private fun Figure(value: String, label: String, onChange: (String) -> Unit) =
    OutlinedTextField(value, onChange, Modifier.fillMaxWidth(), label = { Text(label) }, singleLine = true, shape = RoundedCornerShape(16.dp), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal))

/** Finds a Security by its symbol or name; one nobody has typed yet can be added. */
@Composable
private fun SecuritySheet(currency: String, onClose: () -> Unit, onPick: (Security) -> Unit) {
    var search by rememberSaveable { mutableStateOf("") }
    var adding by rememberSaveable { mutableStateOf(false) }
    if (adding) return NewSecuritySheet(search.trim(), currency, { adding = false }, onClose, onPick)
    val found = load("securities/${search.trim()}") { it.portfolio.listSecurities(search.trim().ifEmpty { null }) }.state
    ChoiceSheet(text(R.string.m_op_security), onClose) {
        OutlinedTextField(search, { search = it.take(100) }, Modifier.fillMaxWidth(), label = { Text(text(R.string.m_op_search)) }, singleLine = true, shape = RoundedCornerShape(16.dp), keyboardOptions = KeyboardOptions(KeyboardCapitalization.Characters))
        val all = found.value
        if (all == null) Footnote(text(found.error?.explanation() ?: R.string.common_loading))
        else if (all.isEmpty()) Footnote(text(R.string.invest_security_none))
        else Rows(all, inset = 16.dp) { ListRow(it.symbol, subtitle = "${it.name} · ${it.currency}", onClick = { onClose(); onPick(it) }) }
        GroupCard { ListRow(text(R.string.invest_security_new), chevron = true, onClick = { adding = true }) }
    }
}

private val SECURITIES = listOf(
    SecurityKind.STOCK to R.string.invest_security_kind_stock, SecurityKind.ETF to R.string.invest_security_kind_etf, SecurityKind.FUND to R.string.invest_security_kind_fund,
    SecurityKind.CRYPTO to R.string.invest_security_kind_crypto, SecurityKind.CASH to R.string.invest_security_kind_cash,
)

/** Adds a Security to the list every User of the server shares: its real name, what it is and its currency matter to all. */
@Composable
private fun NewSecuritySheet(typed: String, usual: String, onBack: () -> Unit, onClose: () -> Unit, onPick: (Security) -> Unit) {
    val act = rememberAct()
    val done = rememberDone(act, onClose)
    var symbol by rememberSaveable { mutableStateOf(typed.uppercase().take(32)) }
    var name by rememberSaveable { mutableStateOf("") }
    var kind by rememberSaveable { mutableStateOf(SecurityKind.STOCK) }
    var currency by rememberSaveable { mutableStateOf(usual) }
    var choosing by rememberSaveable { mutableStateOf(false) }
    ChoiceSheet(text(R.string.invest_security_new), onBack) {
        OutlinedTextField(symbol, { symbol = it.uppercase().take(32) }, Modifier.fillMaxWidth(), label = { Text(text(R.string.invest_security_symbol)) }, singleLine = true, shape = RoundedCornerShape(16.dp), keyboardOptions = KeyboardOptions(KeyboardCapitalization.Characters, autoCorrectEnabled = false))
        OutlinedTextField(name, { name = it.take(200) }, Modifier.fillMaxWidth(), label = { Text(text(R.string.invest_security_name)) }, singleLine = true, shape = RoundedCornerShape(16.dp), keyboardOptions = KeyboardOptions(KeyboardCapitalization.Words))
        Choice(SECURITIES.map { it.first to text(it.second) }, kind) { kind = it }
        GroupCard { PickRow(text(R.string.invest_security_currency), if (Money.digits(currency) != null) currencyName(currency, locale()) else currency) { choosing = true } }
        MainButton(text(R.string.invest_security_create), {
            act(R.string.invest_security_created, then = done, conflict = R.string.invest_error_securityExists) { onPick(it.portfolio.createSecurity(SecurityInput(symbol.trim(), name.trim(), currency, kind))) }
        }, enabled = symbol.isNotBlank() && name.isNotBlank() && !act.busy)
    }
    if (choosing) CurrencySheet(currency, { choosing = false }) { currency = it ?: currency }
}
