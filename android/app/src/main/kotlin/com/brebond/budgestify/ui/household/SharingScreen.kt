package com.brebond.budgestify.ui.household

import android.content.Intent
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.unit.dp
import androidx.lifecycle.viewmodel.compose.viewModel
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.CreateInvitationRequest
import com.brebond.budgestify.api.models.HouseholdInput
import com.brebond.budgestify.api.models.HouseholdKind
import com.brebond.budgestify.api.models.InviteMemberRequest
import com.brebond.budgestify.api.models.Role
import com.brebond.budgestify.app.graph
import com.brebond.budgestify.ui.Act
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.canManage
import com.brebond.budgestify.ui.components.Choice
import com.brebond.budgestify.ui.components.DateDialog
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.FormPage
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.GroupTitle
import com.brebond.budgestify.ui.components.HistorySheet
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.MainButton
import com.brebond.budgestify.ui.components.PickRow
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.day
import com.brebond.budgestify.ui.dayShort
import com.brebond.budgestify.ui.decimalSeparator
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.rememberTyped
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import java.time.LocalDate

/** The Household's default Split rule, from a date on. */
@Composable
fun SharingScreen(householdId: String) {
    val act = rememberAct()
    val decimal = decimalSeparator(locale())
    val admin = LocalBook.current.state.value?.canManage(householdId) == true
    var from by rememberSaveable { mutableStateOf(LocalDate.now().toString()) }
    var picking by remember { mutableStateOf(false) }
    var history by remember { mutableStateOf(false) }
    val data = load("sharing/$householdId") { it.sharers(householdId) to it.sharing.getHouseholdSplitRule(householdId) }
    val loaded = data.state.value
    val draft = viewModel(key = "draft") { DraftHolder() }.of { loaded?.let { (sharers, rule) -> SplitDraft(rule, sharers, null, decimal) } }
    val current = remember(loaded) { loaded?.let { (sharers, rule) -> SplitDraft(rule, sharers, null, decimal).rule } }
    LoadedPage(text(R.string.m_sharing_title), data) {
        block("rule") {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                GroupTitle(text(R.string.m_sharing_default))
                draft?.let { SplitEditor(it, exact = false, everyone = true, enabled = admin) }
            }
        }
        if (admin && draft != null) block("from") {
            Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
                GroupCard { PickRow(text(R.string.m_sharing_from), dayShort(LocalDate.parse(from))) { picking = true } }
                val wanted = draft.rule
                MainButton(text(R.string.common_save), { act(R.string.split_saved) { it.sharing.setHouseholdSplitRule(householdId, wanted!!, from) } }, enabled = wanted != null && (wanted != current || from != LocalDate.now().toString()) && !act.busy)
            }
        }
        block("history") {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                GroupCard { ListRow(text(R.string.history_title), chevron = true, onClick = { history = true }) }
                Footnote(text(if (admin) R.string.m_sharing_how else R.string.m_sharing_admins))
            }
        }
    }
    if (picking) DateDialog(LocalDate.parse(from), { picking = false }) { from = it.toString() }
    if (history) HistorySheet("sharing/$householdId", { history = false }) { it.sharing.getSharingHistory(householdId) }
}

/** Invites someone who has an account by their login; an admin of the server can also send a link to open one. */
@Composable
fun InviteScreen(householdId: String) {
    val act = rememberAct()
    var login by rememberSaveable { mutableStateOf("") }
    var role by rememberSaveable { mutableStateOf(Role.MEMBER) }
    var from by rememberSaveable { mutableStateOf<String?>(null) }
    val trip = LocalBook.current.state.value?.household(householdId)?.kind == HouseholdKind.TRIP
    val data = load("invitations/$householdId") { it.ledger.listHouseholdInvitations(householdId) }
    val share = rememberInvitationLink(act)
    LoadedPage(text(R.string.m_household_invite), data) { sent ->
        block("who") {
            Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
                OutlinedTextField(
                    login, { login = it.trim() }, Modifier.fillMaxWidth(), label = { Text(text(R.string.auth_field_login)) }, supportingText = { Text(text(R.string.m_invite_loginHint)) }, singleLine = true, shape = RoundedCornerShape(16.dp),
                    keyboardOptions = KeyboardOptions(KeyboardCapitalization.None, autoCorrectEnabled = false, imeAction = ImeAction.Done),
                )
                Choice(listOf(Role.MEMBER to text(R.string.m_household_member), Role.ADMIN to text(R.string.m_household_admin)), role) { role = it }
                if (trip) SharesFrom(householdId, from) { from = it }
                MainButton(text(R.string.m_household_invite), { act(R.string.m_invite_sent, then = { login = "" }) { it.ledger.inviteMember(householdId, InviteMemberRequest(login, role, from)) } }, enabled = login.length >= 2 && !act.busy)
                Footnote(text(R.string.m_invite_how))
            }
        }
        if (sent.isNotEmpty()) block("sent") {
            Column {
                GroupTitle(text(R.string.m_invite_waiting))
                Rows(sent, inset = 16.dp) { invitation ->
                    ListRow(invitation.inviteeLogin, subtitle = text(R.string.m_invite_until, "date" to shortDate(invitation.expiresAt.day()))) {
                        TextButton({ act(R.string.m_invite_revoked) { it.ledger.revokeHouseholdInvitation(householdId, invitation.id) } }) { Text(text(R.string.common_cancel), color = MaterialTheme.colorScheme.error) }
                    }
                }
            }
        }
        block("link") { if (book.me.isAdmin) InvitationLink(share, act.busy) }
    }
}

@Composable
private fun InvitationLink(share: () -> Unit, busy: Boolean) = Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
    GroupTitle(text(R.string.m_invite_noAccount))
    FilledTonalButton(share, Modifier.fillMaxWidth().heightIn(min = 56.dp), !busy) { Text(text(R.string.m_invite_link), style = MaterialTheme.typography.titleMedium) }
    Footnote(text(R.string.m_invite_linkHow))
}

/** Makes a link that opens one account on this server within 7 days, and hands it to another app. */
@Composable
fun rememberInvitationLink(act: Act): () -> Unit {
    val context = LocalContext.current
    val server = graph().signedIn?.serverUrl.orEmpty()
    return {
        var link = ""
        act(then = { context.startActivity(Intent.createChooser(Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, link), null)) }) {
            link = "$server/register?invite=${it.auth.createInvitation(CreateInvitationRequest(24 * 7)).token}"
        }
    }
}

/** A new home, or a trip: which one is fixed for good. */
@Composable
fun NewHouseholdScreen(route: Route.NewHousehold) {
    val navigator = LocalNavigator.current
    val act = rememberAct()
    if (LocalBook.current.state.value == null) return
    var name by rememberTyped("name") { mutableStateOf("") }
    val usual = book.households.firstOrNull()?.referenceCurrency ?: book.accounts.firstOrNull()?.currency ?: "CAD"
    var currency by rememberTyped("currency") { mutableStateOf(usual) }
    val save = {
        act(R.string.m_household_created, then = navigator.closing()) {
            it.ledger.createHousehold(HouseholdInput(name.trim(), currency, if (route.trip) HouseholdKind.TRIP else HouseholdKind.HOME, java.time.ZoneId.systemDefault().id))
        }
    }
    FormPage(text(if (route.trip) R.string.m_trip_new else R.string.m_household_create), text(R.string.common_save), save, name.isNotBlank() && com.brebond.budgestify.money.Money.digits(currency) != null, act.busy, name.isNotEmpty()) {
        OutlinedTextField(name, { name = it }, Modifier.fillMaxWidth(), label = { Text(text(R.string.accounts_field_name)) }, singleLine = true, shape = RoundedCornerShape(16.dp), keyboardOptions = KeyboardOptions(KeyboardCapitalization.Sentences))
        OutlinedTextField(currency, { currency = it.uppercase().take(3) }, Modifier.fillMaxWidth(), label = { Text(text(R.string.accounts_field_currency)) }, supportingText = { Text(text(R.string.m_household_currencyHint)) }, singleLine = true, shape = RoundedCornerShape(16.dp), keyboardOptions = KeyboardOptions(KeyboardCapitalization.Characters))
        Footnote(text(if (route.trip) R.string.m_trip_how else R.string.m_household_noneBody), Modifier.padding(horizontal = 0.dp))
    }
}
