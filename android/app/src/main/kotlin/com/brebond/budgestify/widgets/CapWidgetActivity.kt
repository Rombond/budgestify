package com.brebond.budgestify.widgets

import android.appwidget.AppWidgetManager
import android.content.Context
import android.content.Intent
import android.os.Bundle
import android.view.WindowManager
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.LifecycleStartEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.brebond.budgestify.BudgestifyApp
import com.brebond.budgestify.R
import com.brebond.budgestify.app.LocalGraph
import com.brebond.budgestify.app.ThemeChoice
import com.brebond.budgestify.session.Api
import com.brebond.budgestify.session.Session
import com.brebond.budgestify.ui.Book
import com.brebond.budgestify.ui.LocalOwner
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.IconTile
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.explanation
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.start.LockScreen
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.BudgestifyTheme

/** Opened by the home screen, for one Cap widget: which Cap it shows. */
class CapWidgetActivity : ComponentActivity() {
    private val graph get() = (application as BudgestifyApp).graph

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val widget = intent.getIntExtra(AppWidgetManager.EXTRA_APPWIDGET_ID, AppWidgetManager.INVALID_APPWIDGET_ID)
        // Left without a choice: a widget being added is not, one already there keeps its Cap.
        setResult(RESULT_CANCELED, Intent().putExtra(AppWidgetManager.EXTRA_APPWIDGET_ID, widget))
        if (AppWidgetManager.getInstance(this).getAppWidgetInfo(widget)?.provider?.className != CapReceiver::class.java.name) return finish()
        enableEdgeToEdge()
        val choices = CapChoices(this)
        setContent {
            val settings by graph.settings.values.collectAsStateWithLifecycle()
            val session by graph.sessions.session.collectAsStateWithLifecycle()
            val locked by graph.lock.locked.collectAsStateWithLifecycle()
            LifecycleStartEffect(settings.lock) {
                if (settings.lock) window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
                graph.lock.returned(graph.signedIn != null)
                onStopOrDispose { if (!isChangingConfigurations) graph.lock.left() }
            }
            val dark = settings.theme == ThemeChoice.DARK || settings.theme == ThemeChoice.SYSTEM && isSystemInDarkTheme()
            CompositionLocalProvider(LocalGraph provides graph, LocalOwner provides (session as? Session.SignedIn)?.owner.orEmpty()) {
                BudgestifyTheme(dark, settings.dynamicColor) {
                    if (locked && session is Session.SignedIn) LockScreen() else CapList(session is Session.SignedIn, choices[widget]) {
                        choices[widget] = it
                        RefreshWidgets.now(applicationContext)
                        setResult(RESULT_OK, Intent().putExtra(AppWidgetManager.EXTRA_APPWIDGET_ID, widget))
                        finish()
                    }
                }
            }
        }
    }
}

private suspend fun readCaps(api: Api, context: Context): Pair<Book, List<String>> {
    val book = Book.read(api, context)
    return book to capsClosestFirst(api, book).map { it.categoryId }.sortedWith(compareBy(String.CASE_INSENSITIVE_ORDER) { book.category(it)?.name.orEmpty() })
}

@Composable
private fun CapList(signedIn: Boolean, chosen: String?, onChoose: (String?) -> Unit) = Scaffold(
    topBar = {
        TopAppBar({ Text(text(R.string.m_widget_capChoose), Modifier.semantics { heading() }) }, colors = TopAppBarDefaults.topAppBarColors(containerColor = MaterialTheme.colorScheme.background))
    },
    containerColor = MaterialTheme.colorScheme.background,
    contentWindowInsets = WindowInsets.safeDrawing,
) { insets ->
    val context = LocalContext.current.applicationContext
    val caps = if (signedIn) load("widget-caps") { readCaps(it, context) }.state else null
    val check: @Composable () -> Unit = { Icon(painterResource(R.drawable.ic_check), text(R.string.m_chosen), tint = MaterialTheme.colorScheme.primary) }
    LazyColumn(Modifier.fillMaxSize().padding(insets), contentPadding = PaddingValues(16.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        if (caps == null) block("open") { Footnote(text(R.string.m_widget_open)) }
        else {
            block("closest") { GroupCard { ListRow(text(R.string.m_widget_capClosest), onClick = { onChoose(null) }, trailing = if (chosen == null) check else null) } }
            val read = caps.value
            when {
                read == null -> block("wait") { Footnote(text(caps.error?.explanation() ?: R.string.common_loading)) }
                read.second.isEmpty() -> block("none") { Footnote(text(R.string.m_widget_capNone)) }
                else -> block("caps") {
                    val (book, ids) = read
                    Rows(ids) { id ->
                        val category = book.category(id)
                        ListRow(
                            category?.name.orEmpty(), subtitle = category?.category?.householdId?.let { book.household(it)?.name }, leading = { IconTile(book.look(id)) },
                            onClick = { onChoose(id) }, trailing = if (id == chosen) check else null,
                        )
                    }
                }
            }
        }
    }
}
