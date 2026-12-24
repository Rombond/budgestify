package com.brebond.budgestify.ui.components

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.Account
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.text
import java.text.Collator
import java.util.Currency
import java.util.Locale

@Composable
fun AccountSheet(accounts: List<Account>, selected: String?, onClose: () -> Unit, all: String? = null, onPick: (Account?) -> Unit) {
    ChoiceSheet(text(R.string.tx_field_account), onClose) {
        if (all != null) GroupCard { ListRow(all, onClick = { onClose(); onPick(null) }) { if (selected == null) Chosen() } }
        Rows(accounts, inset = 64.dp) { account ->
            ListRow(account.name, subtitle = book.household(account.householdId)?.let { "${text(R.string.accounts_joint)} · ${it.name}" }, leading = { AccountTile(account) }, onClick = { onClose(); onPick(account) }) {
                if (account.id == selected) Chosen() else Amount(account.balance)
            }
        }
    }
}

/** Every currency by its name, those in use first. [automatic] stands for none, given back as null. */
@Composable
fun CurrencySheet(selected: String?, onClose: () -> Unit, automatic: String? = null, onPick: (String?) -> Unit) {
    val locale = locale()
    val used = book.accounts.map { it.currency }.toSet() + book.me.currency
    val sorted = remember(locale, used) {
        val order = Collator.getInstance(locale)
        Currency.getAvailableCurrencies().map { it.currencyCode }.filter { Money.digits(it) != null }.map { it to currencyName(it, locale) }
            .sortedWith { a, b -> order.compare(a.second, b.second) }.partition { it.first in used }
    }
    BottomSheet(onClose) {
        Text(text(R.string.accounts_field_currency), Modifier.fillMaxWidth().padding(bottom = 16.dp).semantics { heading() }, style = MaterialTheme.typography.titleLarge, textAlign = TextAlign.Center)
        LazyColumn(Modifier.weight(1f, fill = false).padding(horizontal = 16.dp)) {
            if (automatic != null) item { ListRow(automatic, onClick = { onClose(); onPick(null) }) { if (selected == null) Chosen() } }
            items(sorted.first + sorted.second) { (code, name) -> ListRow(name, subtitle = code, onClick = { onClose(); onPick(code) }) { if (code == selected) Chosen() } }
        }
    }
}

fun currencyName(code: String, locale: Locale): String = Currency.getInstance(code).getDisplayName(locale).replaceFirstChar { it.titlecase(locale) }

@Composable
private fun Chosen() = Icon(painterResource(R.drawable.ic_check), text(R.string.m_chosen), tint = MaterialTheme.colorScheme.primary)
