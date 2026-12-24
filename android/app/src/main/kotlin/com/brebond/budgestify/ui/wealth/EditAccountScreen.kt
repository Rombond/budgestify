package com.brebond.budgestify.ui.wealth

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Icon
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
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.core.graphics.toColorInt
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.Account
import com.brebond.budgestify.api.models.AccountIcon
import com.brebond.budgestify.api.models.AccountInput
import com.brebond.budgestify.api.models.AccountMoveRequest
import com.brebond.budgestify.api.models.AccountType
import com.brebond.budgestify.api.models.Household
import com.brebond.budgestify.api.models.InvestmentSubtype
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.budget.Chosen
import com.brebond.budgestify.ui.canManage
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.Confirm
import com.brebond.budgestify.ui.components.CurrencySheet
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.FormPage
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.MainButton
import com.brebond.budgestify.ui.components.PickRow
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.SwitchRow
import com.brebond.budgestify.ui.components.currencyName
import com.brebond.budgestify.ui.decimalSeparator
import com.brebond.budgestify.ui.drawable
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.rememberChanged
import com.brebond.budgestify.ui.rememberTyped
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.transactions.DangerButton

/** The Account as it is, to send back with one thing changed. */
fun Account.input() = AccountInput(name, type, currency, openingBalance, householdId, investmentSubtype, hidden, archived, color, icon)

private val TYPES = listOf(
    AccountType.CHECKING to R.string.accounts_type_checking, AccountType.SAVINGS to R.string.accounts_type_savings, AccountType.CREDIT_CARD to R.string.accounts_type_credit_card,
    AccountType.INVESTMENT to R.string.accounts_type_investment, AccountType.LOAN to R.string.accounts_type_loan, AccountType.LINE_OF_CREDIT to R.string.accounts_type_line_of_credit,
    AccountType.CASH to R.string.accounts_type_cash, AccountType.OTHER to R.string.accounts_type_other,
)
private val SUBTYPES = listOf(
    null to R.string.accounts_subtype_none, InvestmentSubtype.TFSA to R.string.accounts_subtype_tfsa, InvestmentSubtype.RRSP to R.string.accounts_subtype_rrsp, InvestmentSubtype.FHSA to R.string.accounts_subtype_fhsa,
    InvestmentSubtype.NON_REGISTERED to R.string.accounts_subtype_non_registered, InvestmentSubtype.CRYPTO to R.string.accounts_subtype_crypto, InvestmentSubtype.OTHER to R.string.accounts_subtype_other,
)

/** The colours offered, the same as on the web, with their names for whoever does not see them. */
private val COLORS = listOf(
    "#3b82f6" to R.string.accounts_color_blue, "#10b981" to R.string.accounts_color_green, "#f97316" to R.string.accounts_color_orange, "#ef4444" to R.string.accounts_color_red, "#eab308" to R.string.accounts_color_yellow,
    "#8b5cf6" to R.string.accounts_color_purple, "#14b8a6" to R.string.accounts_color_teal, "#ec4899" to R.string.accounts_color_pink, "#64748b" to R.string.accounts_color_slate, "#78716c" to R.string.accounts_color_stone,
)
private val ICONS = listOf(
    AccountIcon.LANDMARK to R.string.accounts_icon_landmark, AccountIcon.PIGGY_BANK to R.string.accounts_icon_piggy_bank, AccountIcon.CREDIT_CARD to R.string.accounts_icon_credit_card, AccountIcon.HAND_COINS to R.string.accounts_icon_hand_coins,
    AccountIcon.BANKNOTE to R.string.accounts_icon_banknote, AccountIcon.TRENDING_UP to R.string.accounts_icon_trending_up, AccountIcon.WALLET to R.string.accounts_icon_wallet, AccountIcon.CIRCLE_DOLLAR_SIGN to R.string.accounts_icon_circle_dollar_sign,
    AccountIcon.BRIEFCASE to R.string.accounts_icon_briefcase, AccountIcon.HOUSE to R.string.accounts_icon_house, AccountIcon.CAR to R.string.accounts_icon_car, AccountIcon.SHOPPING_CART to R.string.accounts_icon_shopping_cart,
    AccountIcon.GRADUATION_CAP to R.string.accounts_icon_graduation_cap, AccountIcon.PLANE to R.string.accounts_icon_plane, AccountIcon.HEART to R.string.accounts_icon_heart, AccountIcon.GIFT to R.string.accounts_icon_gift,
    AccountIcon.BITCOIN to R.string.accounts_icon_bitcoin, AccountIcon.BUILDING to R.string.accounts_icon_building, AccountIcon.STORE to R.string.accounts_icon_store,
)

/** Their balance is what is owed: below zero. */
private val DEBTS = setOf(AccountType.CREDIT_CARD, AccountType.LOAN, AccountType.LINE_OF_CREDIT)

private enum class Asking { TYPE, SUBTYPE, OWNER, CURRENCY, DELETE, MOVE_IN, MOVE_OUT }

@Composable
fun EditAccountScreen(route: Route.EditAccount) {
    if (LocalBook.current.state.value == null) return
    val navigator = LocalNavigator.current
    val act = rememberAct()
    val decimal = decimalSeparator(locale())
    val account = book.account(route.id)
    val firstName = account?.name.orEmpty()
    var name by rememberTyped("name") { mutableStateOf(firstName) }
    var type by rememberTyped("type") { mutableStateOf(account?.type ?: AccountType.CHECKING) }
    var subtype by rememberTyped("subtype") { mutableStateOf(account?.investmentSubtype) }
    val usual = book.me.currency ?: book.homes.firstOrNull()?.referenceCurrency ?: book.accounts.firstOrNull()?.currency ?: "CAD"
    var currency by rememberTyped("currency") { mutableStateOf(account?.currency ?: usual) }
    val firstBalance = account?.openingBalance?.input(decimal).orEmpty()
    var typed by rememberTyped("typed") { mutableStateOf(firstBalance) }
    var householdId by rememberTyped("householdId") { mutableStateOf(account?.householdId) }
    var hidden by rememberTyped("hidden") { mutableStateOf(account?.hidden == true) }
    var archived by rememberTyped("archived") { mutableStateOf(account?.archived == true) }
    // Nothing chosen: the server gives the ones of the type.
    var color by rememberTyped("color") { mutableStateOf(account?.color) }
    var icon by rememberTyped("icon") { mutableStateOf(account?.icon) }
    var asking by rememberTyped("asking") { mutableStateOf<Asking?>(null) }

    // A new debt is typed as what is owed.
    val owed = account == null && type in DEBTS
    val opening = (if (typed.isBlank()) Money(0, currency) else Money.parse(typed, currency, decimal))?.let { if (owed) -it.abs() else it }
    val save = {
        val input = AccountInput(name.trim(), type, currency, opening!!, householdId, subtype.takeIf { type == AccountType.INVESTMENT }, hidden, archived, color, icon)
        act(if (account == null) R.string.accounts_created else R.string.accounts_saved, then = navigator.closing()) { if (account == null) it.ledger.createAccount(input) else it.ledger.updateAccount(account.id, input) }
    }
    FormPage(text(if (account == null) R.string.accounts_new else R.string.accounts_edit_title), text(R.string.common_save), save, name.isNotBlank() && opening != null, act.busy, rememberChanged(name, typed, type, subtype, currency, householdId, hidden, archived, color, icon)) {
        OutlinedTextField(name, { name = it }, Modifier.fillMaxWidth(), label = { Text(text(R.string.accounts_field_name)) }, singleLine = true, shape = RoundedCornerShape(16.dp), keyboardOptions = KeyboardOptions(KeyboardCapitalization.Sentences))
        GroupCard {
            PickRow(text(R.string.accounts_field_type), text(TYPES.firstOrNull { it.first == type }?.second ?: R.string.accounts_type_other)) { asking = Asking.TYPE }
            if (type == AccountType.INVESTMENT) {
                RowDivider()
                PickRow(text(R.string.accounts_field_subtype), text(SUBTYPES.firstOrNull { it.first == subtype }?.second ?: R.string.accounts_subtype_other)) { asking = Asking.SUBTYPE }
            }
            if (account == null) {
                RowDivider()
                PickRow(text(R.string.m_account_owner), book.household(householdId)?.name ?: text(R.string.balances_you)) { asking = Asking.OWNER }
                RowDivider()
                PickRow(text(R.string.accounts_field_currency), if (Money.digits(currency) != null) currencyName(currency, locale()) else currency) { asking = Asking.CURRENCY }
            }
        }
        OutlinedTextField(typed, { typed = it }, Modifier.fillMaxWidth(), label = { Text(text(if (account != null) R.string.accounts_field_openingBalance else if (owed) R.string.m_account_owed else R.string.m_account_today)) },
            supportingText = if (account != null) ({ Text(text(R.string.m_account_openingHint)) }) else null, suffix = { Text(currency) }, isError = opening == null, singleLine = true, shape = RoundedCornerShape(16.dp),
            keyboardOptions = KeyboardOptions(keyboardType = if (account == null) KeyboardType.Decimal else KeyboardType.Text))
        if (account == null) Footnote(text(R.string.m_account_connectHint))
        GroupCard {
            Text(text(R.string.accounts_appearance), Modifier.padding(start = 16.dp, top = 16.dp), style = MaterialTheme.typography.bodyLarge)
            FlowRow(Modifier.padding(12.dp)) {
                for ((hex, label) in COLORS) {
                    val words = text(label)
                    val on = color.equals(hex, ignoreCase = true)
                    Box(Modifier.size(48.dp).clip(CircleShape).selectable(on, role = Role.RadioButton) { color = hex }.semantics { contentDescription = words }, Alignment.Center) {
                        Box(Modifier.size(32.dp).background(Color(hex.toColorInt()), CircleShape), Alignment.Center) { if (on) Icon(painterResource(R.drawable.ic_check), null, Modifier.size(20.dp), tint = Color.White) }
                    }
                }
            }
            RowDivider()
            FlowRow(Modifier.padding(12.dp), Arrangement.Start) {
                for ((choice, label) in ICONS) {
                    val on = icon == choice
                    Box(Modifier.size(48.dp).clip(CircleShape).selectable(on, role = Role.RadioButton) { icon = choice }.background(if (on) MaterialTheme.colorScheme.primaryContainer else Color.Transparent), Alignment.Center) {
                        Icon(painterResource(choice.drawable()), text(label), tint = if (on) MaterialTheme.colorScheme.onPrimaryContainer else MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
            }
        }
        if (account != null) {
            GroupCard {
                SwitchRow(text(R.string.accounts_field_hidden), hidden) { hidden = it }
                RowDivider()
                SwitchRow(text(R.string.accounts_field_archived), archived) { archived = it }
                if (account.householdId != null) {
                    RowDivider()
                    ListRow(text(R.string.accounts_move_startOut), chevron = true, onClick = { asking = Asking.MOVE_OUT })
                } else if (book.shareable().any { book.canManage(it.id) }) {
                    RowDivider()
                    ListRow(text(R.string.accounts_move_startIn), chevron = true, onClick = { asking = Asking.MOVE_IN })
                }
            }
            DangerButton(text(R.string.accounts_delete)) { asking = Asking.DELETE }
        }
    }
    val close = { asking = null }
    var target by rememberTyped("target") { mutableStateOf<String?>(null) }
    when (asking) {
        Asking.TYPE -> ChoiceSheet(text(R.string.accounts_field_type), close) { Rows(TYPES, inset = 16.dp) { (choice, label) -> ListRow(text(label), onClick = { type = choice; close() }) { Chosen(type == choice) } } }
        Asking.SUBTYPE -> ChoiceSheet(text(R.string.accounts_field_subtype), close) { Rows(SUBTYPES, inset = 16.dp) { (choice, label) -> ListRow(text(label), onClick = { subtype = choice; close() }) { Chosen(subtype == choice) } } }
        Asking.OWNER -> ChoiceSheet(text(R.string.m_account_owner), close) {
            Rows(listOf(null) + book.shareable().filter { book.canManage(it.id) }, inset = 16.dp) { home -> ListRow(home?.name ?: text(R.string.balances_you), subtitle = home?.let { text(R.string.m_account_jointHint) }, onClick = { householdId = home?.id; close() }) { Chosen(householdId == home?.id) } }
            Footnote(text(R.string.m_account_ownerHow))
        }
        Asking.MOVE_IN -> ChoiceSheet(text(R.string.accounts_move_household), close) {
            Rows(book.shareable().filter { book.canManage(it.id) }, inset = 16.dp) { home -> ListRow(home.name, chevron = true, onClick = { target = home.id; close() }) }
        }
        Asking.MOVE_OUT -> book.household(account?.householdId)?.let { MoveSheet(account!!, it, close) }
        Asking.CURRENCY -> CurrencySheet(currency, close) { currency = it ?: currency }
        Asking.DELETE -> Confirm(text(R.string.m_account_deleteAsk, "name" to account!!.name), text(R.string.m_account_deleteBody), text(R.string.accounts_delete), close) {
            act(R.string.accounts_deleted, then = navigator.closing(under = 1), conflict = R.string.accounts_delete_used) { it.ledger.deleteAccount(account.id) }
        }
        null -> {}
    }
    val home = book.household(target)
    if (home != null && account != null) MoveSheet(account, home) { target = null }
}

/** Gives the Account to [home], or takes it back from there. Its lines follow it: who will see what is said first. */
@Composable
private fun MoveSheet(account: Account, home: Household, onClose: () -> Unit) {
    val navigator = LocalNavigator.current
    val act = rememberAct()
    val leaving = account.householdId != null
    var understood by rememberSaveable { mutableStateOf(false) }
    val title = if (leaving) text(R.string.accounts_move_confirmOutTitle, "name" to account.name) else text(R.string.accounts_move_confirmInTitle, "name" to account.name, "household" to home.name)
    ChoiceSheet(title, onClose) {
        val points = if (leaving) listOf(
            R.drawable.ic_visibility_off to text(R.string.accounts_move_out_1, "household" to home.name), R.drawable.ic_bar_chart to text(R.string.accounts_move_out_2), R.drawable.ic_sell to text(R.string.accounts_move_out_3),
        ) else listOf(
            R.drawable.ic_visibility to text(R.string.accounts_move_in_1, "household" to home.name), R.drawable.ic_group to text(R.string.accounts_move_in_2), R.drawable.ic_sell to text(R.string.accounts_move_in_3),
        )
        GroupCard {
            Column(Modifier.padding(16.dp), Arrangement.spacedBy(16.dp)) {
                for ((icon, words) in points) Row(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                    Icon(painterResource(icon), null, tint = MaterialTheme.colorScheme.primary)
                    Text(words, style = MaterialTheme.typography.bodyMedium)
                }
            }
        }
        Footnote(text(R.string.accounts_move_blockers))
        GroupCard { SwitchRow(text(R.string.accounts_move_understood), understood) { understood = it } }
        MainButton(text(if (leaving) R.string.accounts_move_confirmOut else R.string.accounts_move_confirmIn), {
            act(if (leaving) R.string.accounts_move_doneOut else R.string.accounts_move_doneIn, then = navigator.closing()) { it.ledger.moveAccount(account.id, if (leaving) AccountMoveRequest() else AccountMoveRequest(home.id)) }
        }, enabled = understood && !act.busy)
    }
}
