@file:OptIn(ExperimentalMaterial3Api::class)

package com.brebond.budgestify.ui.components

import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.Account
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.text

@Composable
fun AccountSheet(accounts: List<Account>, selected: String?, onClose: () -> Unit, all: String? = null, onPick: (Account?) -> Unit) {
    ChoiceSheet(text(R.string.tx_field_account), onClose) {
        val check = @Composable { Icon(painterResource(R.drawable.ic_check), text(R.string.m_chosen), tint = MaterialTheme.colorScheme.primary) }
        if (all != null) GroupCard { ListRow(all, onClick = { onClose(); onPick(null) }) { if (selected == null) check() } }
        Rows(accounts, inset = 64.dp) { account ->
            ListRow(account.name, subtitle = book.household(account.householdId)?.let { "${text(R.string.accounts_joint)} · ${it.name}" }, leading = { AccountTile(account) }, onClick = { onClose(); onPick(account) }) {
                if (account.id == selected) check() else Amount(account.balance)
            }
        }
    }
}
