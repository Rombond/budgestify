package com.brebond.budgestify.widgets

import com.brebond.budgestify.ui.monthNow
import com.brebond.budgestify.ui.dayNow
import android.content.Context
import android.os.Build
import android.text.format.DateUtils
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.produceState
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.content.edit
import androidx.glance.ColorFilter
import androidx.glance.GlanceId
import androidx.glance.GlanceModifier
import androidx.glance.Image
import androidx.glance.ImageProvider
import androidx.glance.LocalContext
import androidx.glance.LocalSize
import androidx.glance.action.ActionParameters
import androidx.glance.action.actionParametersOf
import androidx.glance.action.actionStartActivity
import androidx.glance.action.clickable
import androidx.glance.appwidget.GlanceAppWidget
import androidx.glance.appwidget.GlanceAppWidgetManager
import androidx.glance.appwidget.GlanceAppWidgetReceiver
import androidx.glance.appwidget.LinearProgressIndicator
import androidx.glance.appwidget.SizeMode
import androidx.glance.appwidget.cornerRadius
import androidx.glance.appwidget.provideContent
import androidx.glance.appwidget.updateAll
import androidx.glance.background
import androidx.glance.color.ColorProvider
import androidx.glance.layout.Alignment
import androidx.glance.layout.Box
import androidx.glance.layout.Column
import androidx.glance.layout.ColumnScope
import androidx.glance.layout.ContentScale
import androidx.glance.layout.Row
import androidx.glance.layout.Spacer
import androidx.glance.layout.fillMaxSize
import androidx.glance.layout.fillMaxWidth
import androidx.glance.layout.height
import androidx.glance.layout.padding
import androidx.glance.layout.size
import androidx.glance.layout.width
import androidx.glance.text.FontWeight
import androidx.glance.text.Text
import androidx.glance.text.TextStyle
import androidx.glance.unit.ColorProvider
import androidx.work.CoroutineWorker
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.ExistingWorkPolicy
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import com.brebond.budgestify.BudgestifyApp
import com.brebond.budgestify.BuildConfig
import com.brebond.budgestify.MainActivity
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.CapStatus
import com.brebond.budgestify.api.models.DueItem
import com.brebond.budgestify.app.AppGraph
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.session.Api
import com.brebond.budgestify.ui.Book
import com.brebond.budgestify.ui.HIDDEN_AMOUNT
import com.brebond.budgestify.ui.Look
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.nav.Opened
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import kotlinx.coroutines.CancellationException
import java.time.LocalDate
import java.time.ZoneId
import java.time.temporal.ChronoUnit
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.update

private val INK = ColorProvider(day = Color(0xFF16231D), night = Color(0xFFE6EEE9))
private val SOFT = ColorProvider(day = Color(0xFF5C6B63), night = Color(0xFFA9B8B0))
private val CARD = ColorProvider(day = Color.White, night = Color(0xFF1A221E))
private val TRACK = ColorProvider(day = Color(0xFFE6EAE8), night = Color(0xFF303B35))
private val INCOME = ColorProvider(day = Color(0xFF28704A), night = Color(0xFF8AD3A6))
private val BAD = ColorProvider(day = Color(0xFFB3261E), night = Color(0xFFFFB4AB))

private val EVENT = ActionParameters.Key<String>(Opened.EXTRA)

private val Hue.tint get() = ColorProvider(day = light.background, night = dark.background)
private val Hue.ink get() = ColorProvider(day = light.ink, night = dark.ink)
private val Hue.bar get() = ColorProvider(day = light.solid, night = dark.solid)

private fun cad(minor: Long) = Money(minor, "CAD")

/** Amounts stay hidden here when they are in the app, and when the app is locked: anyone holding the phone sees this. */
private fun Money.shown(context: Context, graph: AppGraph, plus: Boolean = false, whole: Boolean = false): String {
    val settings = graph.settings.values.value
    return if (settings.hideAmounts || settings.lock) HIDDEN_AMOUNT else format(context.locale(), plus, whole)
}

/**
 * A widget shows what [read] found, from the last saved answers when the server cannot be reached. Signed out or with
 * nothing saved, it says to open the app.
 */
abstract class Widget<T> : GlanceAppWidget() {
    /** [widget] is its number on the home screen. */
    abstract suspend fun read(context: Context, graph: AppGraph, widget: Int): T?

    /** Invented figures, for the list of widgets of the home screen. */
    abstract fun example(context: Context): T

    @Composable abstract fun Show(data: T)

    override suspend fun providePreview(context: Context, widgetCategory: Int) = provideContent { Show(example(context)) }

    override suspend fun provideGlance(context: Context, id: GlanceId) {
        val first = refreshes.value
        val widget = GlanceAppWidgetManager(context).getAppWidgetId(id)
        val found = tryRead(context, widget)
        provideContent {
            // An update while this session lives only composes again: the figures are read again here.
            val refresh by refreshes.collectAsState()
            val data by produceState(found, refresh) { if (refresh != first) value = tryRead(context, widget) }
            data?.let { Show(it) } ?: Frame("") { Text(context.text(R.string.m_widget_open), style = TextStyle(SOFT, 14.sp)) }
        }
    }

    private suspend fun tryRead(context: Context, widget: Int): T? {
        val graph = (context.applicationContext as BudgestifyApp).graph
        return if (graph.signedIn == null) null else try {
            read(context, graph, widget)
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            null
        }
    }
}

private val refreshes = MutableStateFlow(0)

@Composable
private fun Frame(event: String, background: GlanceModifier = GlanceModifier.background(CARD), content: @Composable ColumnScope.() -> Unit) =
    Column(GlanceModifier.fillMaxSize().cornerRadius(24.dp).then(background).clickable(actionStartActivity<MainActivity>(actionParametersOf(EVENT to event))).padding(16.dp)) { content() }

class LeftText(val amount: String, val perDay: String?)

class LeftToLiveWidget : Widget<LeftText>() {
    override suspend fun read(context: Context, graph: AppGraph, widget: Int): LeftText? {
        val month = monthNow()
        val answer = graph.api.budget.getLeftToLive("$month")
        val totals = answer.together ?: answer.totals
        val usual = if (totals.size > 1) Book.read(graph.api, context).currency else null
        val left = (totals.firstOrNull { it.currency == usual } ?: totals.firstOrNull())?.leftToLive ?: return null
        val days = month.lengthOfMonth() - dayNow().dayOfMonth + 1
        return LeftText(left.shown(context, graph, whole = true), if (left.isNegative) null else context.text(R.string.m_widget_perDay, "amount" to left.per(days).shown(context, graph, whole = true)))
    }

    override fun example(context: Context) = cad(269200).let { LeftText(it.format(context.locale(), whole = true), context.text(R.string.m_widget_perDay, "amount" to it.per(9).format(context.locale(), whole = true))) }

    @Composable override fun Show(data: LeftText) = Frame(Opened.LEFT_TO_LIVE, GlanceModifier.background(ImageProvider(R.drawable.widget_house), ContentScale.Crop)) {
        Text(LocalContext.current.text(R.string.home_ltl_heading), style = TextStyle(INK, 14.sp, FontWeight.Medium), maxLines = 1)
        // Two lines rather than a cut amount, which would be a wrong one.
        Text(data.amount, style = TextStyle(INK, 22.sp, FontWeight.Bold), maxLines = 2)
        if (data.perDay != null) Text(data.perDay, style = TextStyle(INK, 13.sp), maxLines = 2)
    }
}

/** The Cap each widget shows, by the category it is on; none: the closest to its limit. */
class CapChoices(context: Context) {
    private val prefs = context.getSharedPreferences("widgets", Context.MODE_PRIVATE)

    operator fun get(widget: Int): String? = prefs.getString("cap/$widget", null)
    operator fun set(widget: Int, categoryId: String?) = prefs.edit { putString("cap/$widget", categoryId) }
}

/** This month's, the User's own and those of their Households. The first is the closest to its limit, or furthest past it. */
suspend fun capsClosestFirst(api: Api, book: Book): List<CapStatus> {
    val scopes = listOf(null) + book.households.filterNot { it.archived }.map { it.id }
    return scopes.flatMap { api.budget.getCapStatus("${monthNow()}", it).statuses }.filter { it.cap.minor > 0 }.sortedByDescending { it.share }
}

private val CapStatus.share get() = spent.minor / cap.minor.toFloat()

sealed interface CapShown
class CapText(val categoryId: String, val name: String, val look: Look, val left: String, val over: Boolean, val share: Float) : CapShown
/** No Cap to show, and why. */
class NoCap(val why: String) : CapShown

/** The Cap chosen for it, else the closest to its limit. */
class CapWidget : Widget<CapShown>() {
    override suspend fun read(context: Context, graph: AppGraph, widget: Int): CapShown {
        val book = Book.read(graph.api, context)
        val chosen = CapChoices(context)[widget]
        val caps = capsClosestFirst(graph.api, book)
        // Another Cap in place of one that is gone would pass for the one chosen.
        val cap = (if (chosen == null) caps.firstOrNull() else caps.firstOrNull { it.categoryId == chosen })
            ?: return NoCap(context.text(if (chosen == null) R.string.m_widget_capNone else R.string.m_widget_capGone))
        val words = if (cap.over) R.string.budget_caps_overBy else R.string.budget_caps_remaining
        return CapText(cap.categoryId, book.category(cap.categoryId)?.name.orEmpty(), book.look(cap.categoryId), context.text(words, "amount" to cap.remaining.abs().shown(context, graph)), cap.over, cap.share)
    }

    override fun example(context: Context) = Look(R.drawable.ic_shopping_bag, Hue.YELLOW).let { CapText("", context.text(R.string.m_widget_shopping), it, context.text(R.string.budget_caps_remaining, "amount" to cad(1000).format(context.locale())), false, 0.92f) }

    @Composable override fun Show(data: CapShown) = when (data) {
        is CapText -> Show(data)
        is NoCap -> Frame(Opened.CAPS) { Text(data.why, style = TextStyle(SOFT, 13.sp)) }
    }

    @Composable private fun Show(data: CapText) = Frame(Opened.CAP + data.categoryId) {
        Tile(data.look)
        Spacer(GlanceModifier.defaultWeight())
        Text(data.name, style = TextStyle(SOFT, 13.sp), maxLines = 1)
        Text(data.left, style = TextStyle(if (data.over) BAD else INK, 16.sp, FontWeight.Bold), maxLines = 2)
        Spacer(GlanceModifier.height(8.dp))
        LinearProgressIndicator(data.share.coerceIn(0f, 1f), GlanceModifier.fillMaxWidth().height(8.dp), if (data.over) BAD else data.look.hue.bar, TRACK)
    }
}

class DueText(val name: String, val look: Look, val day: String, val amount: String, val income: Boolean)

/** As many as its height holds. */
class UpcomingWidget : Widget<List<DueText>>() {
    override val sizeMode = SizeMode.Exact
    override val previewSizeMode = SizeMode.Responsive(setOf(DpSize(250.dp, 180.dp)))

    override suspend fun read(context: Context, graph: AppGraph, widget: Int): List<DueText> {
        val book = Book.read(graph.api, context)
        val today = dayNow()
        val open = setOf(DueItem.State.OVERDUE, DueItem.State.DUE, DueItem.State.UPCOMING)
        return graph.api.recurring.listDueItems("${today.minusDays(30)}", "${today.plusDays(30)}").filter { it.state in open }.sortedBy { it.date }.take(MOST).map {
            DueText(it.chargeName, book.look(book.charge(it.chargeId)?.categoryId), day(context, LocalDate.parse(it.date), today), it.amount.shown(context, graph, plus = true), !it.amount.isNegative)
        }
    }

    private fun day(context: Context, date: LocalDate, today: LocalDate): String {
        if (date == today) return context.text(R.string.m_day_today)
        if (date == today.plusDays(1)) return context.text(R.string.m_day_tomorrow)
        val flags = if (ChronoUnit.DAYS.between(today, date) in 0..6) DateUtils.FORMAT_SHOW_WEEKDAY else DateUtils.FORMAT_SHOW_DATE or DateUtils.FORMAT_ABBREV_MONTH or DateUtils.FORMAT_NO_YEAR
        return DateUtils.formatDateTime(context, date.atTime(12, 0).atZone(ZoneId.systemDefault()).toInstant().toEpochMilli(), flags).replaceFirstChar(Char::titlecase)
    }

    override fun example(context: Context) = dayNow().let { today ->
        listOf(
            DueText(context.text(R.string.m_widget_salary), Look(R.drawable.ic_payments, Hue.GREEN), day(context, today.plusDays(2), today), cad(198500).format(context.locale(), true), true),
            DueText(context.text(R.string.m_widget_rent), Look(R.drawable.ic_key, Hue.BLUE), day(context, today.plusDays(9), today), cad(-145000).format(context.locale()), false),
        )
    }

    @Composable override fun Show(data: List<DueText>) = Frame(Opened.DUE_ITEMS) {
        val context = LocalContext.current
        Text(context.text(R.string.due_title), style = TextStyle(SOFT, 13.sp, FontWeight.Medium))
        if (data.isEmpty()) Text(context.text(R.string.m_widget_nothing), style = TextStyle(INK, 14.sp))
        // The margins and the title, then a row each, which grow with the size of the text.
        val scale = context.resources.configuration.fontScale.coerceAtLeast(1f)
        val room = ((LocalSize.current.height.value - 32 - 18 * scale) / (8 + 36 * scale)).toInt()
        for (item in data.take(room.coerceAtLeast(1))) Row(GlanceModifier.fillMaxWidth().padding(top = 8.dp), verticalAlignment = Alignment.CenterVertically) {
            Tile(item.look)
            Spacer(GlanceModifier.width(12.dp))
            Column(GlanceModifier.defaultWeight()) {
                Text(item.name, style = TextStyle(INK, 14.sp, FontWeight.Medium), maxLines = 1)
                Text(item.day, style = TextStyle(SOFT, 12.sp), maxLines = 1)
            }
            Text(item.amount, style = TextStyle(if (item.income) INCOME else INK, 14.sp, FontWeight.Medium), maxLines = 1)
        }
    }

    private companion object {
        const val MOST = 6
    }
}

@Composable
private fun Tile(look: Look) = Box(GlanceModifier.size(36.dp).cornerRadius(10.dp).background(look.hue.tint), Alignment.Center) {
    Image(ImageProvider(look.icon), null, GlanceModifier.size(22.dp), colorFilter = ColorFilter.tint(look.hue.ink))
}

/** Drawn again every few hours while a widget is on the home screen: without network the days still go by. */
abstract class Receiver(override val glanceAppWidget: GlanceAppWidget) : GlanceAppWidgetReceiver() {
    override fun onEnabled(context: Context) {
        super.onEnabled(context)
        val request = PeriodicWorkRequestBuilder<RefreshWidgets>(3, TimeUnit.HOURS).build()
        WorkManager.getInstance(context).enqueueUniquePeriodicWork("widgets", ExistingPeriodicWorkPolicy.UPDATE, request)
    }
}

class LeftToLiveReceiver : Receiver(LeftToLiveWidget())
class CapReceiver : Receiver(CapWidget()) {
    override fun onDeleted(context: Context, appWidgetIds: IntArray) {
        super.onDeleted(context, appWidgetIds)
        val choices = CapChoices(context)
        appWidgetIds.forEach { choices[it] = null }
    }
}
class UpcomingReceiver : Receiver(UpcomingWidget())

private val ALL = listOf(LeftToLiveWidget(), CapWidget(), UpcomingWidget())

/** Draws again the widgets that are on the home screen; without one this reads nothing. Says whether there was one. */
suspend fun refreshWidgets(context: Context): Boolean {
    val placed = ALL.filter { GlanceAppWidgetManager(context).getGlanceIds(it.javaClass).isNotEmpty() }
    refreshes.update { it + 1 }
    for (widget in placed) widget.updateAll(context)
    return placed.isNotEmpty()
}

class RefreshWidgets(context: Context, parameters: WorkerParameters) : CoroutineWorker(context, parameters) {
    override suspend fun doWork(): Result {
        if (!refreshWidgets(applicationContext)) WorkManager.getInstance(applicationContext).cancelUniqueWork("widgets")
        return Result.success()
    }

    companion object {
        fun now(context: Context) {
            WorkManager.getInstance(context).enqueueUniqueWork("widgets-now", ExistingWorkPolicy.REPLACE, OneTimeWorkRequestBuilder<RefreshWidgets>().build())
        }
    }
}

/** Hands the pictures of the widgets to the home screen, once per version: the system limits how often. */
suspend fun showWidgetPreviews(context: Context) {
    val prefs = context.getSharedPreferences("widgets", Context.MODE_PRIVATE)
    if (Build.VERSION.SDK_INT < 35 || prefs.getInt("previews", 0) == BuildConfig.VERSION_CODE) return
    val manager = GlanceAppWidgetManager(context)
    for (receiver in listOf(LeftToLiveReceiver::class, CapReceiver::class, UpcomingReceiver::class)) manager.setWidgetPreviews(receiver)
    prefs.edit().putInt("previews", BuildConfig.VERSION_CODE).apply()
}
