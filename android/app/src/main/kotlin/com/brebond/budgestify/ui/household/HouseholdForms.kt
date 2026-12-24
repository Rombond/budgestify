package com.brebond.budgestify.ui.household

import android.icu.util.TimeZone
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.HouseholdInput
import com.brebond.budgestify.api.models.HouseholdKind
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.components.BottomSheet
import com.brebond.budgestify.ui.components.Confirm
import com.brebond.budgestify.ui.components.CurrencySheet
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.FormPage
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.PickRow
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.SwitchRow
import com.brebond.budgestify.ui.components.currencyName
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.rememberChanged
import com.brebond.budgestify.ui.rememberTyped
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.transactions.DangerButton
import java.time.ZoneId

/** A new home, or a trip: which one is fixed for good. */
@Composable
fun NewHouseholdScreen(route: Route.NewHousehold) {
    val navigator = LocalNavigator.current
    val act = rememberAct()
    if (LocalBook.current.state.value == null) return
    var name by rememberTyped("name") { mutableStateOf("") }
    val usual = book.currency
    var currency by rememberTyped("currency") { mutableStateOf(usual) }
    var picking by rememberTyped("picking") { mutableStateOf(false) }
    val zone = book.me.timezone ?: ZoneId.systemDefault().id
    val save = {
        act(R.string.m_household_created, then = navigator.closing()) {
            it.ledger.createHousehold(HouseholdInput(name.trim(), currency, if (route.trip) HouseholdKind.TRIP else HouseholdKind.HOME, zone))
        }
    }
    FormPage(text(if (route.trip) R.string.m_trip_new else R.string.m_household_create), text(R.string.common_save), save, name.isNotBlank(), act.busy, rememberChanged(name, currency)) {
        NameField(name) { name = it }
        GroupCard { PickRow(text(R.string.accounts_field_currency), currencyName(currency, locale())) { picking = true } }
        Footnote(text(R.string.m_household_currencyHint))
        Footnote(text(if (route.trip) R.string.m_trip_how else R.string.m_household_noneBody))
    }
    if (picking) CurrencySheet(currency, { picking = false }) { if (it != null) currency = it }
}

private enum class HouseholdPick { CURRENCY, ZONE, DELETE }

/** For its admins: its name, what it counts in, its day, and putting it away or deleting it. */
@Composable
fun EditHouseholdScreen(householdId: String) {
    val navigator = LocalNavigator.current
    val act = rememberAct()
    if (LocalBook.current.state.value == null) return
    val household = book.household(householdId) ?: return
    val trip = household.kind == HouseholdKind.TRIP
    var name by rememberTyped("name") { mutableStateOf(household.name) }
    var currency by rememberTyped("currency") { mutableStateOf(household.referenceCurrency) }
    var zone by rememberTyped("zone") { mutableStateOf(household.timezone) }
    var archived by rememberTyped("archived") { mutableStateOf(household.archived) }
    var picking by rememberTyped("picking") { mutableStateOf<HouseholdPick?>(null) }
    val save = { act(R.string.m_household_saved, then = navigator.closing()) { it.ledger.updateHousehold(householdId, HouseholdInput(name.trim(), currency, timezone = zone, archived = archived)) } }
    val dirty = rememberChanged(name, currency, zone, archived)
    FormPage(text(if (trip) R.string.accounts_edit else R.string.m_household_settings), text(R.string.common_save), save, name.isNotBlank() && dirty, act.busy, dirty) {
        NameField(name) { name = it }
        GroupCard {
            PickRow(text(R.string.households_field_referenceCurrency), currencyName(currency, locale())) { picking = HouseholdPick.CURRENCY }
            RowDivider()
            PickRow(text(R.string.households_timezone_title), zone.replace('_', ' ')) { picking = HouseholdPick.ZONE }
        }
        Footnote(text(R.string.households_timezone_hint))
        GroupCard { SwitchRow(text(if (trip) R.string.m_trip_over else R.string.households_archive), archived) { archived = it } }
        Footnote(text(R.string.households_archive_hint))
        DangerButton(text(R.string.households_delete)) { picking = HouseholdPick.DELETE }
    }
    val close = { picking = null }
    when (picking) {
        HouseholdPick.CURRENCY -> CurrencySheet(currency, close) { if (it != null) currency = it }
        HouseholdPick.ZONE -> ZoneSheet(zone, close) { zone = it }
        HouseholdPick.DELETE -> Confirm(text(R.string.m_account_deleteAsk, "name" to household.name), null, text(R.string.households_delete_confirm), close) {
            // A trip was opened from its own page, which goes too.
            act(R.string.households_deleted, then = navigator.closing(if (trip) 1 else 0), onProblem = { act.say(if (it == R.string.error_conflict) R.string.households_delete_used else it) }) { it.ledger.deleteHousehold(householdId) }
        }
        null -> {}
    }
}

@Composable
private fun NameField(name: String, onChange: (String) -> Unit) = OutlinedTextField(
    name, { onChange(it.take(100)) }, Modifier.fillMaxWidth(), label = { Text(text(R.string.households_field_name)) }, singleLine = true,
    shape = RoundedCornerShape(16.dp), keyboardOptions = KeyboardOptions(KeyboardCapitalization.Sentences),
)

@Composable
private fun ZoneSheet(selected: String, onClose: () -> Unit, onPick: (String) -> Unit) {
    val zones = remember { (TimeZone.getAvailableIDs(TimeZone.SystemTimeZoneType.CANONICAL_LOCATION, null, null) + selected).sorted() }
    val list = rememberLazyListState((zones.indexOf(selected) - 2).coerceAtLeast(0))
    BottomSheet(onClose) {
        Text(text(R.string.households_timezone_title), Modifier.fillMaxWidth().padding(bottom = 16.dp).semantics { heading() }, style = MaterialTheme.typography.titleLarge, textAlign = TextAlign.Center)
        LazyColumn(Modifier.weight(1f, fill = false).padding(horizontal = 16.dp), list) {
            items(zones) { zone ->
                ListRow(zone.replace('_', ' '), onClick = { onClose(); onPick(zone) }) { if (zone == selected) Icon(painterResource(R.drawable.ic_check), text(R.string.m_chosen), tint = MaterialTheme.colorScheme.primary) }
            }
        }
    }
}
