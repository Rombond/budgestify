package com.brebond.budgestify.ui.components

import androidx.compose.foundation.Canvas
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.clipRect
import androidx.compose.ui.graphics.drawscope.scale
import androidx.compose.ui.graphics.drawscope.translate
import androidx.compose.ui.graphics.drawscope.withTransform
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.PathParser
import com.brebond.budgestify.ui.theme.LocalPalette

private class SceneColors(
    val sky: Color, val horizon: Color, val moon: Color, val stars: Color, val hill: Color, val ground: Color, val tree: Color,
    val wall: Color, val wallShade: Color, val roof: Color, val roofShade: Color, val door: Color, val window: Color,
)

private val Sunset = SceneColors(
    Color(0xFFF6CF9C), Color(0xFFFAE3BA), Color(0xFFFFF4D2), Color.Transparent, Color(0xFF7FB08C), Color(0xFF3F7D5B), Color(0xFF1F4D37),
    Color(0xFFFFF6E6), Color(0xFFECDCC4), Color(0xFFC4574A), Color(0xFFA8463D), Color(0xFFA8463D), Color(0xFFFFD05C),
)
private val Night = SceneColors(
    Color(0xFF0D2A1F), Color(0xFF143A2B), Color(0xFFF1EAD0), Color(0xFFCFE8D8), Color(0xFF1D5A3F), Color(0xFF123F2C), Color(0xFF082016),
    Color(0xFFE2DCCB), Color(0xFFBDB5A2), Color(0xFFB9574B), Color(0xFF944339), Color(0xFF7D3A32), Color(0xFFFFCF66),
)

val sceneSky: Color @Composable get() = if (LocalPalette.current.dark) Night.sky else Sunset.sky

/** None on the left of the house: the figures of Left to live are written there. */
private val STARS = listOf(560 to 20, 640 to 46, 690 to 96, 700 to 28, 770 to 40, 850 to 24, 905 to 60, 975 to 40)

private object Shapes {
    private fun path(data: String): Path = PathParser().parsePathString(data).toPath()
    val horizon = path("M-5000 200C-4300 150-3600 230-2900 190S-1900 150-1500 186S-540 226-300 196S160 200 380 176S800 128 1000 150V300H-5000Z")
    val hill = path("M-5000 240C-4300 214-3600 262-2900 236S-1900 216-1500 240S-400 252-300 252S-80 255 60 234S330 226 480 208S800 156 1000 194V300H-5000Z")
    val ground = path("M-5000 284C-4300 270-3600 296-2900 282S-1900 274-1500 286S-400 292-300 292S-90 296 40 284S400 272 570 252S850 226 1000 242V300H-5000Z")
    val pine = path("M-4 0V-14H4V0Z M0-78 18-44H10L23-14H-23L-10-44H-18Z")
    val chimney = path("M836 122V76H853V136Z")
    val roof = path("M712 154 797 86 882 154Z")
    val roofShade = path("M712 154 797 86 804 92 727 154Z")
    val door = path("M784 244V186H810V244Z")
    val way = path("M784 239H810L838 300H742Z")
}

/** The web's house (`house-scene.svelte`): at sunset in light, at night in dark. Framed on its bottom right, whatever the width. */
@Composable
fun HouseScene(modifier: Modifier = Modifier) {
    val colors = if (LocalPalette.current.dark) Night else Sunset
    val shapes = remember { Shapes }
    // Kept as an image: scrolling moves it instead of filling its shapes again for every frame.
    Canvas(modifier.graphicsLayer { compositingStrategy = CompositingStrategy.Offscreen }) {
        drawRect(colors.sky)
        val scale = minOf(size.width / 400f, size.height / 300f)
        clipRect {
            withTransform({
                translate(size.width - 1000 * scale, size.height - 300 * scale)
                scale(scale, scale, Offset.Zero)
            }) { scene(colors, shapes) }
        }
    }
}

private fun DrawScope.scene(colors: SceneColors, shapes: Shapes) {
    for ((x, y) in STARS) drawCircle(colors.stars, 1.5f, Offset(x.toFloat(), y.toFloat()))
    drawPath(shapes.horizon, colors.horizon)
    drawCircle(colors.moon, 24f, Offset(935f, 96f))
    drawPath(shapes.hill, colors.hill)
    for ((x, y, size) in listOf(Triple(655f, 222f, 0.8f), Triple(692f, 226f, 1.1f), Triple(930f, 222f, 1.2f), Triple(968f, 224f, 0.85f))) {
        translate(x, y) { scale(size, size, Offset.Zero) { drawPath(shapes.pine, colors.tree) } }
    }
    drawPath(shapes.chimney, colors.roofShade)
    drawRect(colors.wall, Offset(728f, 150f), Size(138f, 92f))
    drawRect(colors.wallShade, Offset(728f, 150f), Size(138f, 11f))
    drawPath(shapes.roof, colors.roof)
    drawPath(shapes.roofShade, colors.roofShade)
    drawCircle(colors.window, 9f, Offset(797f, 128f))
    for (x in listOf(742f, 822f)) {
        drawRect(colors.window, Offset(x, 176f), Size(30f, 30f))
        drawLine(colors.door, Offset(x + 15, 176f), Offset(x + 15, 206f), 2.5f)
        drawLine(colors.door, Offset(x, 191f), Offset(x + 30, 191f), 2.5f)
    }
    drawPath(shapes.door, colors.door)
    drawCircle(colors.window, 2f, Offset(805f, 216f))
    drawPath(shapes.ground, colors.ground)
    drawPath(shapes.way, colors.window, alpha = 0.22f)
}
