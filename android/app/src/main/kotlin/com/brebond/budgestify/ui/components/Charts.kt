package com.brebond.budgestify.ui.components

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

/** A curve over time. [description] says in words what it shows: its figures are never only in the drawing. */
@Composable
fun LineChart(values: List<Long>, color: Color, description: String, modifier: Modifier = Modifier, height: Dp = 160.dp) {
    Canvas(modifier.fillMaxWidth().height(height).semantics { contentDescription = description }) {
        if (values.isEmpty()) return@Canvas
        val points = if (values.size == 1) values + values else values
        val low = points.min().toDouble()
        val range = (points.max() - low).takeIf { it > 0 } ?: 1.0
        val top = 16.dp.toPx()
        val room = size.height * 0.72f
        fun at(index: Int) = Offset(size.width * index / (points.size - 1), top + (room * (1 - (points[index] - low) / range)).toFloat())
        val line = Path().apply {
            moveTo(at(0).x, at(0).y)
            for (i in 1 until points.size) lineTo(at(i).x, at(i).y)
        }
        val area = Path().apply {
            addPath(line)
            lineTo(size.width, size.height)
            lineTo(0f, size.height)
            close()
        }
        drawPath(area, color.copy(alpha = 0.16f))
        drawPath(line, color, style = Stroke(2.5.dp.toPx(), cap = StrokeCap.Round, join = StrokeJoin.Round))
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
