package com.brebond.budgestify.ui.transactions

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.Transaction
import com.brebond.budgestify.api.models.TransactionPage
import com.brebond.budgestify.ui.text

/** The first [pages] pages of a list, and whether there is [more] after them. */
class Paged(val lines: List<Transaction>, val more: Boolean)

suspend fun paged(pages: Int, read: suspend (cursor: String?) -> TransactionPage): Paged {
    val lines = mutableListOf<Transaction>()
    var cursor: String? = null
    repeat(pages) {
        val page = read(cursor)
        lines += page.transactions
        cursor = page.nextCursor ?: return Paged(lines, false)
    }
    return Paged(lines, true)
}

@Composable
fun LoadMore(onClick: () -> Unit) = TextButton(onClick, Modifier.fillMaxWidth().heightIn(min = 56.dp)) { Text(text(R.string.tx_loadMore)) }
