package dev.gazedrop.xr.ui.theme

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

object GazeDropTokens {
    // T27: eye/hand targets must stay within the 60-64dp comfortable hit range.
    val MinHitTarget = 64.dp
    val InnerRadius = 16.dp
    val OuterRadius = 22.dp
    // T27: spacing between consent/decision actions so gaze or pinch cannot
    // trigger the neighbouring button by accident (>= 20dp).
    val ActionSpacing = 20.dp
}

object GazeDropPalette {
    val Paper = Color(0xFFFEFEFF)
    val Inset = Color(0xFFF1F3F5)
    val Selected = Color(0xFFE5EDF7)
    val Ink = Color(0xFF18212C)
    val Secondary = Color(0xFF4C5967)
    val Line = Color(0xFFDBDFE4)
    val Accent = Color(0xFF205B89)
    val Error = Color(0xFF913C32)

    val ToolbarGlass = Brush.linearGradient(listOf(Color(0xFAFFFFFF), Color(0xE8F3F6F9), Color(0xDEDCE5ED)))
    val Glass = Brush.linearGradient(listOf(Color.White, Color(0xFFF9FBFC), Color(0xFFEBF0F4)))
    val Well = Brush.linearGradient(listOf(Color(0xFFE5ECF1), Color(0xFFF2F5F7), Color(0xFFF8FAFB)))
    val SelectedGlass = Brush.linearGradient(listOf(Color(0xFFF2F9FF), Color(0xFFDCEAF4)))
    val PrimaryGlass = Brush.linearGradient(listOf(Color(0xFF3C627C), Color(0xFF21435D), Color(0xFF15374F)))
    val GlassEdge = Brush.linearGradient(0.0f to Color.White, 0.3f to Color(0xD6FFFFFF),
        0.64f to Color(0x35ACB9C5), 1.0f to Color(0x838F9EAA))
    val PrimaryEdge = Brush.linearGradient(listOf(Color(0xFF809DAD), Color(0xFF3C627C), Color(0xFF223F53)))
}

internal fun Modifier.glassSurface(
    shape: Shape,
    fill: Brush = GazeDropPalette.Glass,
    edge: Brush = GazeDropPalette.GlassEdge,
    lift: Dp = 0.dp,
): Modifier {
    val surface = if (lift > 0.dp) shadow(lift, shape, clip = false) else this
    return surface.clip(shape).background(fill).border(1.dp, edge, shape)
}
