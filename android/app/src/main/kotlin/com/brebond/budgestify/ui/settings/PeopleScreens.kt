package com.brebond.budgestify.ui.settings

import android.content.Intent
import android.text.format.DateUtils
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.ChangePasswordRequest
import com.brebond.budgestify.api.models.Invitation
import com.brebond.budgestify.api.models.ManagedUser
import com.brebond.budgestify.api.models.Session
import com.brebond.budgestify.api.models.UpdateUserRequest
import com.brebond.budgestify.app.graph
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.components.ActionIcon
import com.brebond.budgestify.ui.components.Avatar
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.Confirm
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.GroupTitle
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.MainButton
import com.brebond.budgestify.ui.components.MenuRow
import com.brebond.budgestify.ui.components.MenuTile
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.day
import com.brebond.budgestify.ui.household.rememberInvitationLink
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import com.brebond.budgestify.ui.transactions.DangerButton
import java.time.OffsetDateTime

/** "Il y a 2 heures", in the words of the system. */
@Composable
fun ago(time: OffsetDateTime): String = if (time.isAfter(OffsetDateTime.now().minusMinutes(1))) text(R.string.m_time_now) else DateUtils.getRelativeTimeSpanString(time.toInstant().toEpochMilli(), System.currentTimeMillis(), DateUtils.MINUTE_IN_MILLIS).toString()

@Composable
fun SecurityScreen() {
    val act = rememberAct()
    var changing by remember { mutableStateOf(false) }
    var ending by remember { mutableStateOf<Session?>(null) }
    var endingAll by remember { mutableStateOf(false) }
    val data = load("sessions") { it.auth.listSessions() }
    LoadedPage(text(R.string.security_title), data) { sessions ->
        block("lock") {
            GroupCard {
                LockRows()
                RowDivider(64.dp)
                MenuRow(R.drawable.ic_lock, Hue.SLATE, text(passwordTitle(book.me.hasPassword))) { changing = true }
            }
        }
        block("sessions") {
            Column {
                GroupTitle(text(R.string.m_security_devices))
                Rows(sessions.sortedByDescending { it.current }, inset = 64.dp) { session ->
                    val phone = session.deviceName != null
                    ListRow(
                        if (session.current) text(R.string.security_sessions_current) else session.deviceName ?: browser(session.userAgent),
                        subtitle = if (session.current) text(R.string.m_security_active) else ago(session.lastSeenAt), leading = { MenuTile(if (phone) R.drawable.ic_smartphone else R.drawable.ic_computer, if (session.current) Hue.GREEN else Hue.SLATE) },
                    ) { if (!session.current) TextButton({ ending = session }) { Text(text(R.string.m_remove), color = MaterialTheme.colorScheme.error) } }
                }
            }
        }
        if (sessions.size > 1) block("others") { DangerButton(text(R.string.m_security_endOthers)) { endingAll = true } }
    }
    if (changing) PasswordSheet(book.me.hasPassword) { changing = false }
    ending?.let { session -> Confirm(text(R.string.m_security_endAsk), text(R.string.m_security_endBody), text(R.string.m_remove), { ending = null }) { act(R.string.security_sessions_ended) { it.auth.endSession(session.id) } } }
    if (endingAll) Confirm(text(R.string.m_security_endOthers), text(R.string.m_security_endBody), text(R.string.m_security_endOthers), { endingAll = false }) { act(R.string.m_security_othersEnded) { it.auth.endOtherSessions() } }
}

/** "Firefox · Linux" out of what a browser says of itself. */
@Composable
private fun browser(agent: String): String {
    val name = listOf("Edg" to "Edge", "OPR" to "Opera", "Firefox" to "Firefox", "Chrome" to "Chrome", "Safari" to "Safari").firstOrNull { it.first in agent }?.second
    val system = listOf("Android" to "Android", "iPhone" to "iPhone", "iPad" to "iPad", "Windows" to "Windows", "Mac OS" to "macOS", "Linux" to "Linux").firstOrNull { it.first in agent }?.second
    return listOfNotNull(name, system).joinToString(" · ").ifEmpty { text(R.string.security_sessions_unknown) }
}

private fun passwordTitle(has: Boolean) = if (has) R.string.security_password_submit else R.string.security_password_title

/** Someone who only signs in with SSO [has] none yet: the server then wants a recent login instead. */
@Composable
private fun PasswordSheet(has: Boolean, onClose: () -> Unit) {
    val act = rememberAct()
    // Never kept across a restart of the app.
    var now by remember { mutableStateOf("") }
    var next by remember { mutableStateOf("") }
    ChoiceSheet(text(passwordTitle(has)), onClose) {
        for ((value, label, change) in listOfNotNull(if (has) Triple(now, R.string.security_password_current) { it: String -> now = it } else null, Triple(next, R.string.security_password_new) { it: String -> next = it })) {
            OutlinedTextField(value, change, Modifier.fillMaxWidth(), label = { Text(text(label)) }, singleLine = true, shape = RoundedCornerShape(16.dp), visualTransformation = PasswordVisualTransformation(), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password))
        }
        Footnote(text(R.string.security_password_description))
        MainButton(text(if (has) R.string.security_password_submit else R.string.common_save), { act(R.string.security_password_changed, then = onClose) { it.auth.changePassword(ChangePasswordRequest(next, now.takeIf { has })) } }, enabled = (!has || now.isNotEmpty()) && next.length >= 8 && !act.busy)
    }
}

private class People(val users: List<ManagedUser>, val invitations: List<Invitation>)

@Composable
fun UsersScreen() {
    val act = rememberAct()
    val context = LocalContext.current
    val server = graph().signedIn?.serverUrl.orEmpty()
    var opened by remember { mutableStateOf<ManagedUser?>(null) }
    var disabling by remember { mutableStateOf<ManagedUser?>(null) }
    val invite = rememberInvitationLink(act)
    val data = load("users") { People(it.auth.listUsers(), it.auth.listInvitations().filter { invitation -> invitation.status == Invitation.Status.PENDING }) }
    LoadedPage(text(R.string.users_title), data, actions = { ActionIcon(R.drawable.ic_add, text(R.string.users_invite_action), invite) }) { people ->
        block("users") {
            Rows(people.users) { user ->
                val you = user.id == book.me.id
                val about = listOfNotNull(user.login, text(R.string.users_admin).takeIf { user.isAdmin }, text(R.string.balances_you).takeIf { you }, text(R.string.users_disabledBadge).takeIf { user.disabled })
                ListRow(user.displayName, subtitle = about.joinToString(" · "), leading = { Avatar(user.displayName, people.users.indexOf(user)) }, chevron = !you, onClick = if (you) null else ({ opened = user }))
            }
        }
        if (people.invitations.isNotEmpty()) block("invitations") {
            Column {
                GroupTitle(text(R.string.m_users_waiting))
                Rows(people.invitations, inset = 64.dp) { invitation ->
                    ListRow(text(R.string.m_users_invitation, "date" to shortDate(invitation.createdAt.day())), subtitle = text(R.string.m_invite_until, "date" to shortDate(invitation.expiresAt.day())), leading = { MenuTile(R.drawable.ic_mail, Hue.ORANGE) }) {
                        TextButton({ act(R.string.invitations_revoked) { it.auth.revokeInvitation(invitation.id) } }) { Text(text(R.string.common_cancel), color = MaterialTheme.colorScheme.error) }
                    }
                }
            }
        }
        block("how") { Footnote(text(R.string.m_invite_linkHow)) }
    }
    opened?.let { user ->
        ChoiceSheet(user.displayName, { opened = null }) {
            GroupCard {
                // Who cannot sign in has no use for a new password.
                if (!user.disabled) ListRow(text(R.string.users_resetPassword), subtitle = text(R.string.m_users_resetHow), onClick = {
                    var link = ""
                    act(then = { opened = null; context.startActivity(Intent.createChooser(Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, link), null)) }) { link = "$server/reset-password?token=${it.auth.createPasswordReset(user.id).token}" }
                })
                if (!user.disabled) RowDivider()
                ListRow(text(if (user.disabled) R.string.users_enable else R.string.users_disable), titleColor = if (user.disabled) MaterialTheme.colorScheme.onSurface else MaterialTheme.colorScheme.error, onClick = {
                    if (user.disabled) act(R.string.m_settings_saved, then = { opened = null }) { it.auth.updateUser(user.id, UpdateUserRequest(false)) }
                    else { opened = null; disabling = user }
                })
            }
        }
    }
    disabling?.let { user ->
        Confirm(text(R.string.users_disable), text(R.string.users_confirmDisable, "name" to user.displayName), text(R.string.users_disable), { disabling = null }) { act(R.string.m_settings_saved) { it.auth.updateUser(user.id, UpdateUserRequest(true)) } }
    }
}
