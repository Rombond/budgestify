package com.brebond.budgestify.ui.wealth

import androidx.annotation.StringRes
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.ui.Loading
import com.brebond.budgestify.ui.explanation
import com.brebond.budgestify.ui.keeping
import com.brebond.budgestify.ui.text

/** What a [chart] draws, read on its own: the page neither waits for it nor fails with it, it says here why there is no curve. */
@Composable
fun <T> Curve(read: Loading<List<T>>, @StringRes few: Int, chart: @Composable (List<T>) -> Unit) {
    val points = read.keeping().state.value
    val problem = read.state.error.takeIf { read.state.value == null }
    when {
        problem != null -> Instead(text(problem.explanation()))
        points == null -> Waiting()
        points.size < 2 -> Instead(text(few))
        else -> chart(points)
    }
}

/** While the curve is read; [words] when it takes long enough to say why. */
@Composable
fun Waiting(words: String? = null) = Column(Modifier.fillMaxWidth().heightIn(min = 196.dp).padding(24.dp), Arrangement.spacedBy(16.dp, Alignment.CenterVertically), Alignment.CenterHorizontally) {
    val label = text(R.string.common_loading)
    CircularProgressIndicator(Modifier.semantics { if (words == null) contentDescription = label })
    if (words != null) Text(words, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center)
}

@Composable
private fun Instead(words: String) = Box(Modifier.fillMaxWidth().heightIn(min = 196.dp).padding(24.dp), Alignment.Center) {
    Text(words, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center)
}
