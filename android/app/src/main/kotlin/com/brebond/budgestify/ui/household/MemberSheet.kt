package com.brebond.budgestify.ui.household

import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.Member
import com.brebond.budgestify.api.models.MemberRoleRequest
import com.brebond.budgestify.api.models.Role
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.canManage
import com.brebond.budgestify.ui.components.Choice
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.Confirm
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.transactions.DangerButton

/** Whether something can be done about this Member: by an admin, or by oneself. */
@Composable
fun mayManage(householdId: String, member: Member): Boolean = member.userId == book.me.id || book.canManage(householdId)

/** The role of a Member, for the admins, and their leaving. [onLeft] once oneself is no longer in the Household. */
@Composable
fun MemberSheet(householdId: String, member: Member, onClose: () -> Unit, onLeft: () -> Unit = {}) {
    val act = rememberAct()
    val me = member.userId == book.me.id
    val lastAdmin = member.role == Role.ADMIN && book.members[householdId].orEmpty().count { it.role == Role.ADMIN } == 1
    var lowering by remember { mutableStateOf(false) }
    var leaving by remember { mutableStateOf(false) }
    val give = { role: Role ->
        onClose()
        act(R.string.m_household_saved) { it.ledger.setMemberRole(householdId, member.userId, MemberRoleRequest(role)) }
    }
    ChoiceSheet(member.displayName, onClose) {
        // The server keeps at least one admin: with a single one there is nothing to choose.
        if (lastAdmin) Footnote(text(R.string.households_role_lastAdmin))
        else {
            if (book.canManage(householdId)) Choice(listOf(Role.MEMBER to text(R.string.m_household_member), Role.ADMIN to text(R.string.m_household_admin)), member.role) { role ->
                if (role != member.role && !act.busy) if (me) lowering = true else give(role)
            }
            DangerButton(text(if (me) R.string.households_leave else R.string.households_remove)) { leaving = true }
        }
    }
    if (lowering) Confirm(text(R.string.households_confirmLowerRole), null, text(R.string.m_household_lowerRole), { lowering = false }) { give(Role.MEMBER) }
    if (leaving) Confirm(if (me) text(R.string.households_leaveLabel, "household" to book.household(householdId)?.name.orEmpty()) else text(R.string.m_trip_removeGuest, "name" to member.displayName), text(if (me) R.string.m_household_leaveBody else R.string.m_household_removeBody), text(if (me) R.string.households_leave else R.string.households_remove), { leaving = false }) {
        onClose()
        act(if (me) R.string.m_household_left else R.string.m_household_removed, then = if (me) onLeft else ({})) { it.ledger.removeMember(householdId, member.userId) }
    }
}
