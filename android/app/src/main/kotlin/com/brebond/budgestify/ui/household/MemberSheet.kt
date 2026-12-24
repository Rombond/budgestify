package com.brebond.budgestify.ui.household

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.Member
import com.brebond.budgestify.api.models.MemberRoleRequest
import com.brebond.budgestify.api.models.Role
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.canManage
import com.brebond.budgestify.ui.components.Avatar
import com.brebond.budgestify.ui.components.Choice
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.Confirm
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.Value
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.transactions.DangerButton

@Composable
fun roleName(role: Role): String = text(if (role == Role.ADMIN) R.string.m_household_admin else R.string.m_household_member)

/** Who a Member is, their role, which the admins can change, and their leaving, by an admin or oneself. [onLeft] once oneself is no longer in the Household. */
@Composable
fun MemberSheet(householdId: String, member: Member, onClose: () -> Unit, onLeft: () -> Unit = {}) {
    val act = rememberAct()
    val me = member.userId == book.me.id
    val members = book.members[householdId].orEmpty()
    val admin = book.canManage(householdId)
    // The server keeps at least one admin: with a single one there is nothing to choose.
    val lastAdmin = member.role == Role.ADMIN && members.count { it.role == Role.ADMIN } == 1
    var lowering by remember { mutableStateOf(false) }
    var leaving by remember { mutableStateOf(false) }
    val give = { role: Role ->
        onClose()
        act(R.string.m_household_saved) { it.ledger.setMemberRole(householdId, member.userId, MemberRoleRequest(role)) }
    }
    ChoiceSheet(member.displayName, onClose) {
        Column(Modifier.fillMaxWidth(), Arrangement.spacedBy(8.dp), Alignment.CenterHorizontally) {
            Avatar(member.displayName, members.indexOfFirst { it.userId == member.userId }.coerceAtLeast(0), 72.dp)
            Text(member.login, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        if (admin && !lastAdmin) Choice(listOf(Role.MEMBER to roleName(Role.MEMBER), Role.ADMIN to roleName(Role.ADMIN)), member.role) { role ->
            if (role != member.role && !act.busy) if (me) lowering = true else give(role)
        } else GroupCard { ListRow(text(R.string.households_field_role), label = true) { Value(roleName(member.role)) } }
        Footnote(text(R.string.m_household_memberAbout))
        if (admin || me) if (lastAdmin) Footnote(text(R.string.households_role_lastAdmin)) else DangerButton(text(if (me) R.string.households_leave else R.string.households_remove)) { leaving = true }
    }
    if (lowering) Confirm(text(R.string.households_confirmLowerRole), null, text(R.string.m_household_lowerRole), { lowering = false }) { give(Role.MEMBER) }
    if (leaving) Confirm(if (me) text(R.string.households_leaveLabel, "household" to book.household(householdId)?.name.orEmpty()) else text(R.string.m_trip_removeGuest, "name" to member.displayName), text(if (me) R.string.m_household_leaveBody else R.string.m_household_removeBody), text(if (me) R.string.households_leave else R.string.households_remove), { leaving = false }) {
        onClose()
        act(if (me) R.string.m_household_left else R.string.m_household_removed, then = if (me) onLeft else ({})) { it.ledger.removeMember(householdId, member.userId) }
    }
}
