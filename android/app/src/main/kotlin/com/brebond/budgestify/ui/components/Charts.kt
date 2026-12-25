package com.brebond.budgestify.ui.components

import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.awaitHorizontalTouchSlopOrCancellation
import androidx.compose.foundation.gestures.horizontalDrag
import androidx.compose.foundation.gestures.waitForUpOrCancellation
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.input.pointer.pointerInput
import com.brebond.budgestify.ui.date
import com.brebond.budgestify.ui.theme.LocalPalette
import java.time.LocalDate
import kotlin.math.roundToInt
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.wrapContentWidth
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.FilterChip
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.coerceAtLeast
import androidx.compose.ui.unit.dp

/** A moment of a curve: [size] places it, [amount] says it. */
class Point(val day: LocalDate, val size: Long, val amount: String)

/**
 * A curve over time. A finger on it reads a day; [description] says in words what it shows: its figures are never
 * only in the drawing.
 */
@Composable
fun LineChart(points: List<Point>, color: Color, description: String, modifier: Modifier = Modifier, height: Dp = 160.dp, zero: Color? = null) {
    if (points.isEmpty()) return
    var chosen by remember(points) { mutableStateOf<Int?>(null) }
    val low = points.minOf { it.size }.toDouble()
    val range = (points.maxOf { it.size } - low).takeIf { it > 0 } ?: 1.0
    val card = LocalPalette.current.card
    Column(modifier.fillMaxWidth()) {
        // Always there: the curve must not move under the finger.
        val read = points[chosen ?: points.lastIndex]
        Row(Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, top = 12.dp).clearAndSetSemantics {}, Arrangement.SpaceBetween) {
            Text(date(read.day, "dMMMyyyy"), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Text(read.amount, style = MaterialTheme.typography.titleSmall)
        }
        Canvas(
            Modifier.fillMaxWidth().height(height).pointerInput(points) {
                fun at(x: Float) = (x / size.width * points.lastIndex).roundToInt().coerceIn(0, points.lastIndex)
                awaitEachGesture {
                    // Up or down, the finger scrolls the page.
                    val down = awaitFirstDown(requireUnconsumed = false)
                    chosen = at(down.position.x)
                    val drag = awaitHorizontalTouchSlopOrCancellation(down.id) { change, _ -> change.consume() }
                    if (drag != null) horizontalDrag(drag.id) { chosen = at(it.position.x); it.consume() } else waitForUpOrCancellation()
                    chosen = null
                }
            }.semantics { contentDescription = description },
        ) {
            val top = 16.dp.toPx()
            val room = size.height * 0.72f
            fun at(index: Int) = Offset(if (points.size == 1) index * size.width else size.width * index / points.lastIndex, top + (room * (1 - (points[index.coerceAtMost(points.lastIndex)].size - low) / range)).toFloat())
            val last = points.lastIndex.coerceAtLeast(1)
            val line = Path().apply {
                moveTo(at(0).x, at(0).y)
                for (i in 1..last) lineTo(at(i).x, at(i).y)
            }
            val area = Path().apply {
                addPath(line)
                lineTo(size.width, size.height)
                lineTo(0f, size.height)
                close()
            }
            drawPath(area, color.copy(alpha = 0.16f))
            // A gain can be a loss: where it changes from one to the other.
            if (zero != null && low < 0 && low + range > 0) {
                val y = top + (room * (1 + low / range)).toFloat()
                drawLine(zero, Offset(0f, y), Offset(size.width, y), 1.dp.toPx(), pathEffect = PathEffect.dashPathEffect(floatArrayOf(4.dp.toPx(), 4.dp.toPx())))
            }
            drawPath(line, color, style = Stroke(2.5.dp.toPx(), cap = StrokeCap.Round, join = StrokeJoin.Round))
            chosen?.let {
                val spot = at(it)
                drawLine(color.copy(alpha = 0.4f), Offset(spot.x, 0f), Offset(spot.x, size.height), 1.5.dp.toPx())
                drawCircle(card, 8.dp.toPx(), spot)
                drawCircle(color, 5.dp.toPx(), spot)
            }
        }
    }
}

/** One choice among a few, all visible. */
@Composable
fun <T> Choice(options: List<Pair<T, String>>, selected: T, modifier: Modifier = Modifier, onSelect: (T) -> Unit) {
    val measurer = rememberTextMeasurer()
    val style = MaterialTheme.typography.labelLarge
    BoxWithConstraints(modifier.fillMaxWidth()) {
        // Side by side each has the same room. When a label is cut there, they go on as many lines as they need.
        val room = with(LocalDensity.current) { (maxWidth / options.size - 26.dp).roundToPx() }
        if (options.any { measurer.measure(it.second, style, maxLines = 1).size.width > room }) {
            FlowRow(Modifier.fillMaxWidth().selectableGroup(), Arrangement.spacedBy(8.dp)) {
                for ((value, label) in options) FilterChip(value == selected, { onSelect(value) }, { Text(label, Modifier.padding(vertical = 8.dp)) }, Modifier.semantics { role = Role.RadioButton }, shape = CircleShape)
            }
        } else SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth()) {
            options.forEachIndexed { index, (value, label) ->
                SegmentedButton(value == selected, { onSelect(value) }, SegmentedButtonDefaults.itemShape(index, options.size), icon = {}) {
                    Text(label, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
        }
    }
}

/** One bar per month, the last one standing out. Each is its short name, its size and its figure in words. */
@Composable
fun BarChart(bars: List<Triple<String, Long, String>>, color: Color, last: Color, modifier: Modifier = Modifier) {
    val most = bars.maxOf { it.second }.coerceAtLeast(1)
    Row(modifier.fillMaxWidth(), Arrangement.spacedBy(12.dp)) {
        bars.forEachIndexed { index, (name, size, figure) ->
            Column(Modifier.weight(1f).clearAndSetSemantics { contentDescription = "$name, $figure" }, horizontalAlignment = Alignment.CenterHorizontally) {
                Box(Modifier.fillMaxWidth().height(110.dp), Alignment.BottomCenter) {
                    Box(Modifier.fillMaxWidth().height((110 * size.coerceAtLeast(0) / most.toFloat()).dp.coerceAtLeast(4.dp)).clip(RoundedCornerShape(8.dp)).background(if (index == bars.lastIndex) last else color))
                }
                // Side by side the names grow only as long as they fit, and one wider than its bar is not cut.
                val density = LocalDensity.current
                CompositionLocalProvider(LocalDensity provides Density(density.density, density.fontScale.coerceAtMost(1.5f))) {
                    Text(name, Modifier.padding(top = 6.dp).wrapContentWidth(unbounded = true), softWrap = false, style = MaterialTheme.typography.labelMedium, maxLines = 1, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
        }
    }
}
