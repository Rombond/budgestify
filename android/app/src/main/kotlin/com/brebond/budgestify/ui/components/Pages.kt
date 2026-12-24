@file:OptIn(ExperimentalMaterial3Api::class)

package com.brebond.budgestify.ui.components

import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.remember
import com.brebond.budgestify.ui.nav.LocalBesideList
import com.brebond.budgestify.ui.nav.LocalSaysMessages
import androidx.annotation.DrawableRes
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.calculateEndPadding
import androidx.compose.foundation.layout.calculateStartPadding
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LargeTopAppBar
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.window.core.layout.WindowSizeClass
import com.brebond.budgestify.R
import com.brebond.budgestify.app.graph
import com.brebond.budgestify.ui.Loading
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.explanation
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.LocalSnackbar
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import com.brebond.budgestify.ui.windowSize
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import kotlinx.coroutines.launch

/** Text and rows are no longer comfortable to read past this width. */
private val MAX_WIDTH = 720.dp

/**
 * A screen: its title, what it does, then a list of cards that scrolls under the system bars. A [root] screen has the large title
 * and no arrow; a pushed one has the arrow, except as the second pane of a wide window.
 */
@Composable
fun Page(
    title: String,
    root: Boolean = false,
    actions: @Composable RowScope.() -> Unit = {},
    onRefresh: (() -> Unit)? = null,
    refreshing: Boolean = false,
    listState: LazyListState = rememberLazyListState(),
    /** In place of the title and its actions while something else goes on: lines being selected. */
    bar: (@Composable () -> Unit)? = null,
    bottomBar: @Composable () -> Unit = {},
    content: LazyListScope.() -> Unit,
) {
    // A short window (a phone on its side) has no room for the large title.
    val large = root && windowSize().isHeightAtLeastBreakpoint(WindowSizeClass.HEIGHT_DP_MEDIUM_LOWER_BOUND)
    val collapsing = TopAppBarDefaults.exitUntilCollapsedScrollBehavior()
    val pinned = TopAppBarDefaults.pinnedScrollBehavior()
    val scroll = if (large && bar == null) collapsing else pinned
    if (root) {
        val toTop = LocalNavigator.current.toTop
        LaunchedEffect(toTop, listState, scroll) {
            // On its own: a finger on the list stops this one, not those to come.
            toTop.collect {
                launch {
                    listState.animateScrollToItem(0)
                    scroll.state.heightOffset = 0f
                }
            }
        }
    }
    val colors = TopAppBarDefaults.topAppBarColors(containerColor = MaterialTheme.colorScheme.background, scrolledContainerColor = MaterialTheme.colorScheme.surfaceContainer)
    val name: @Composable () -> Unit = { Text(title, Modifier.semantics { heading() }, maxLines = 1, overflow = TextOverflow.Ellipsis) }
    Scaffold(
        Modifier.nestedScroll(scroll.nestedScrollConnection),
        topBar = {
            if (bar != null) bar()
            else if (large) LargeTopAppBar(name, actions = actions, scrollBehavior = scroll, colors = colors)
            else TopAppBar(name, navigationIcon = { if (!root) BackButton() }, actions = actions, scrollBehavior = scroll, colors = colors)
        },
        bottomBar = bottomBar,
        snackbarHost = { if (LocalSaysMessages.current) SnackbarHost(LocalSnackbar.current) },
        containerColor = MaterialTheme.colorScheme.background,
        contentWindowInsets = WindowInsets.safeDrawing,
    ) { insets ->
        // The bar is opaque: the list starts under it, and goes behind the navigation bar.
        val top = Modifier.fillMaxSize().padding(top = insets.calculateTopPadding()).consumeWindowInsets(insets)
        val list = @Composable {
            LazyColumn(
                Modifier.fillMaxSize(), listState,
                contentPadding = insets.sidesAndBottom(16.dp, bottom = 24.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                content = content,
            )
        }
        if (onRefresh == null) Box(top) { list() } else PullToRefreshBox(refreshing, onRefresh, top) { list() }
    }
}

@Composable
private fun PaddingValues.sidesAndBottom(side: Dp, bottom: Dp): PaddingValues {
    val direction = LocalLayoutDirection.current
    return PaddingValues(calculateStartPadding(direction) + side, 8.dp, calculateEndPadding(direction) + side, calculateBottomPadding() + bottom)
}

/** A block of a [Page], no wider than is comfortable to read. */
fun LazyListScope.block(key: Any? = null, gap: Boolean = true, content: @Composable () -> Unit) {
    item(key = key) {
        Box(Modifier.widthIn(max = MAX_WIDTH).fillMaxWidth()) { content() }
        if (gap) Spacer(Modifier.height(16.dp))
    }
}

@Composable
fun BackButton() {
    val navigator = LocalNavigator.current
    if (navigator.canGoBack && !LocalBesideList.current) ActionIcon(R.drawable.ic_arrow_back, text(R.string.m_back), navigator::back)
}

@Composable
fun ActionIcon(@DrawableRes icon: Int, label: String, onClick: () -> Unit) {
    IconButton(onClick) { Icon(painterResource(icon), label) }
}

/** Shows what was read, or why it was not. Data already there stays, with the time it dates from when offline. */
@Composable
fun <T> LoadedPage(
    title: String,
    loading: Loading<T>,
    root: Boolean = false,
    actions: @Composable RowScope.() -> Unit = {},
    listState: LazyListState = rememberLazyListState(),
    /** Something to do before reading again when the page is pulled down. */
    onPull: (() -> Unit)? = null,
    /** What chooses the data to read: it stays while that is read, and when it fails, to choose something else. */
    choices: LazyListScope.() -> Unit = {},
    bar: (@Composable () -> Unit)? = null,
    bottomBar: @Composable () -> Unit = {},
    content: LazyListScope.(T) -> Unit,
) {
    val state = loading.state
    val book = LocalBook.current
    val error = state.error ?: book.state.error
    val graph = graph()
    // Everything on screen, not only what this page reads: an invitation, what is beside it.
    val refresh = { onPull?.invoke(); graph.changed() }
    val offlineSince by graph.savedAnswers.offlineSince.collectAsStateWithLifecycle()
    // The list holds on to the row it showed first: what comes above it at the top of the page would stay out of sight.
    val notices = if (state.value == null) 0 else (if (offlineSince != null) 1 else 0) + (if (error != null) 1 else 0)
    val said = remember { intArrayOf(0) }
    SideEffect {
        if (notices > said[0] && !listState.canScrollBackward) listState.requestScrollToItem(0)
        said[0] = notices
    }
    Page(title, root, actions, refresh, state.loading && state.value != null, listState, bar, bottomBar) {
        if (offlineSince != null && state.value != null) block("offline") {
            val time = DateTimeFormatter.ofLocalizedTime(FormatStyle.SHORT).withLocale(locale()).withZone(ZoneId.systemDefault()).format(offlineSince)
            Notice(R.drawable.ic_cloud_off, text(R.string.m_offline_title), text(R.string.m_offline_since, "time" to time))
        }
        if (book.state.value != null) choices()
        val value = state.value
        when {
            value != null && book.state.value != null -> {
                if (error != null) block("error") { Notice(R.drawable.ic_error, text(error.explanation()), hue = Hue.RED) }
                content(value)
            }
            error != null -> block("failed") { Failed(error, refresh) }
            else -> skeleton()
        }
    }
}

private fun LazyListScope.skeleton() = block("skeleton") {
    val gray = MaterialTheme.colorScheme.surfaceContainerHigh
    val label = text(R.string.common_loading)
    Column(Modifier.semantics(mergeDescendants = true) { contentDescription = label }, Arrangement.spacedBy(16.dp)) {
        Box(Modifier.fillMaxWidth().height(200.dp).clip(CardShape).background(gray))
        GroupCard {
            repeat(4) {
                Row(Modifier.padding(16.dp), Arrangement.spacedBy(16.dp), Alignment.CenterVertically) {
                    Box(Modifier.size(40.dp).clip(RoundedCornerShape(12.dp)).background(gray))
                    Column(Modifier.weight(1f), Arrangement.spacedBy(8.dp)) {
                        Box(Modifier.size(140.dp, 12.dp).clip(RoundedCornerShape(6.dp)).background(gray))
                        Box(Modifier.size(96.dp, 10.dp).clip(RoundedCornerShape(5.dp)).background(gray))
                    }
                    Box(Modifier.size(64.dp, 12.dp).clip(RoundedCornerShape(6.dp)).background(gray))
                }
            }
        }
    }
}

@Composable
fun Failed(error: Throwable, retry: () -> Unit) =
    Message(R.drawable.ic_link_off, Hue.RED, text(R.string.error_title), text(error.explanation()), text(R.string.error_retry), retry)

/** A whole page with nothing to show: why, and what to do about it. */
@Composable
fun Message(
    @DrawableRes icon: Int, hue: Hue, title: String, body: String,
    action: String? = null, onAction: () -> Unit = {}, second: String? = null, onSecond: () -> Unit = {},
) {
    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 48.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        Box(Modifier.size(96.dp).clip(RoundedCornerShape(28.dp)).background(hue.colors.background), Alignment.Center) {
            Icon(painterResource(icon), null, Modifier.size(44.dp), tint = hue.colors.ink)
        }
        Spacer(Modifier.height(24.dp))
        Text(title, Modifier.semantics { heading() }, style = MaterialTheme.typography.titleLarge, textAlign = TextAlign.Center)
        Spacer(Modifier.height(4.dp))
        Text(body, style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center)
        Spacer(Modifier.height(24.dp))
        if (action != null) MainButton(action, onAction, Modifier.widthIn(max = 320.dp))
        if (second != null) TextButton(onSecond, Modifier.heightIn(min = 48.dp)) { Text(second) }
    }
}

/** The one filled button of a screen. */
@Composable
fun MainButton(label: String, onClick: () -> Unit, modifier: Modifier = Modifier, enabled: Boolean = true) =
    Button(onClick, modifier.fillMaxWidth().heightIn(min = 56.dp), enabled) { Text(label, style = MaterialTheme.typography.titleMedium) }
