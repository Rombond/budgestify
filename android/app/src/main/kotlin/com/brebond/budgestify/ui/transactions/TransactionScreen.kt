package com.brebond.budgestify.ui.transactions

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.ui.TRANSFER
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.IconTile
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.Value
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.components.title
import com.brebond.budgestify.ui.fullDate
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.text
import java.time.LocalDate

@Composable
fun TransactionScreen(id: String) {
    val line = load("transaction/$id") { it.ledger.getTransaction(id) }
    LoadedPage(text(R.string.tx_title), line) { data ->
        block("head") {
            Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
                IconTile(if (data.transferId != null) TRANSFER else book.look(data.categoryId), 64.dp)
                Spacer(Modifier.height(16.dp))
                Text(data.amount.text(plus = true), style = MaterialTheme.typography.displaySmall)
                Text(data.title(), style = MaterialTheme.typography.titleMedium, textAlign = TextAlign.Center)
                Text(fullDate(LocalDate.parse(data.date)), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        block("facts") {
            GroupCard {
                ListRow(text(R.string.tx_field_account)) { Value(book.account(data.accountId)?.name ?: text(R.string.tx_otherMemberAccount)) }
                RowDivider()
                ListRow(text(R.string.tx_field_category)) { Value(book.category(data.categoryId)?.path ?: text(R.string.tx_noCategory)) }
            }
        }
        data.bankDescription?.let { block("bank") { GroupCard { ListRow(text(R.string.tx_bankDescription), subtitle = it) } } }
    }
}
