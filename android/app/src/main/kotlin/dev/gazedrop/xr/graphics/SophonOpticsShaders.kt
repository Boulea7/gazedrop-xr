package dev.gazedrop.xr.graphics

import android.graphics.RuntimeShader
import android.os.Build
import androidx.annotation.RequiresApi
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.ShaderBrush
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import dev.gazedrop.xr.ui.theme.GazeDropPalette
import kotlin.math.PI
import kotlin.math.cos
import kotlin.math.min
import kotlin.math.sin

/**
 * Original copyright-clean AGSL GPU shaders inspired by Kiroshi cyber-optics & Trisolaran Sophons:
 * 1. RADAR_SWEEP_AGSL: Rotating cyan/amber phosphor radar sweep + concentric orbital grids.
 * 2. KIROSHI_LOCK_RING_AGSL: 1.0s contracting 4-corner bracket reticle + 12-segment optical lock ring.
 * 3. SOPHON_BEAM_ARC_AGSL: High-velocity neon Bézier data-stream arc with traveling Sophon packets.
 */
object SophonAgslShaders {
    const val RADAR_SWEEP_AGSL: String = """
        uniform float2 uResolution;
        uniform float uTime;
        uniform float4 uCyan;
        uniform float4 uAmber;

        half4 main(float2 fragCoord) {
            float2 center = float2(uResolution.x * 0.5, uResolution.y * 0.52);
            float maxR = min(uResolution.x, uResolution.y) * 0.44;
            float2 p = fragCoord - center;
            float r = length(p);
            float nr = r / max(maxR, 1.0);

            if (nr > 1.06) {
                return half4(0.0);
            }

            // Concentric radar rings at 0.34, 0.66, 0.98
            float ring1 = smoothstep(2.0, 0.0, abs(nr - 0.34) * maxR) * 0.36;
            float ring2 = smoothstep(2.0, 0.0, abs(nr - 0.66) * maxR) * 0.44;
            float ring3 = smoothstep(2.4, 0.0, abs(nr - 0.98) * maxR) * 0.58;

            // Crosshair + diagonal tactical hairlines inside radar disc
            float inside = step(nr, 0.985);
            float axisH = smoothstep(1.4, 0.0, abs(p.y)) * inside * 0.16;
            float axisV = smoothstep(1.4, 0.0, abs(p.x)) * inside * 0.16;
            float diag1 = smoothstep(1.6, 0.0, abs(p.x - p.y) * 0.707) * inside * 0.08;
            float diag2 = smoothstep(1.6, 0.0, abs(p.x + p.y) * 0.707) * inside * 0.08;

            // Rotating radar sweep beam with soft phosphor trail
            float ang = atan(p.y, p.x); // -pi..pi
            float sweep = mod(uTime * 1.15, 6.2831853) - 3.14159265;
            float diff = mod(sweep - ang + 6.2831853, 6.2831853);
            float trail = exp(-diff * 2.8) * inside * (0.28 * (0.35 + 0.65 * nr));
            float leading = smoothstep(0.032, 0.0, diff) * inside * 0.75;

            // Subtle Sophon radial pulse expanding outward
            float pulseR = fract(uTime * 0.28);
            float pulse = smoothstep(3.0, 0.0, abs(nr - pulseR) * maxR) * (1.0 - pulseR) * 0.35;

            float3 col = uCyan.rgb * (ring1 + ring2 + ring3 + axisH + axisV + diag1 + diag2 + trail + leading)
                       + uAmber.rgb * (pulse + ring3 * 0.25);
            float alpha = clamp(ring1 + ring2 + ring3 + axisH + axisV + diag1 + diag2 + trail + leading + pulse, 0.0, 0.92);
            return half4(half3(col * alpha), half(alpha));
        }
    """

    const val KIROSHI_LOCK_RING_AGSL: String = """
        uniform float2 uResolution;
        uniform float2 uCenter;
        uniform float uTime;
        uniform float uProgress;
        uniform float uLocked;
        uniform float uRadius;
        uniform float4 uCyan;
        uniform float4 uAmber;

        half4 main(float2 fragCoord) {
            float2 p = fragCoord - uCenter;
            float2 ap = abs(p);
            float prog = clamp(uProgress, 0.0, 1.0);

            // Brackets contract smoothly as gaze dwell approaches 1.0s lock
            float boxHalf = mix(uRadius * 1.52, uRadius * 1.02, smoothstep(0.0, 1.0, prog));
            float armLen = boxHalf * mix(0.38, 0.56, prog);
            float thick = mix(2.4, 3.8, prog);

            float dx = abs(ap.x - boxHalf);
            float dy = abs(ap.y - boxHalf);
            float inArmX = step(boxHalf - armLen, ap.x) * step(ap.x, boxHalf + thick);
            float inArmY = step(boxHalf - armLen, ap.y) * step(ap.y, boxHalf + thick);

            float bracket = clamp(smoothstep(thick, 0.0, dy) * inArmX + smoothstep(thick, 0.0, dx) * inArmY, 0.0, 1.0);
            float bloom = clamp(exp(-dy * 0.22) * inArmX + exp(-dx * 0.22) * inArmY, 0.0, 1.0) * 0.48;

            // Segmented 12-arc circular lock ring filling clockwise
            float dist = length(p);
            float ringR = uRadius * 0.78;
            float ringBand = smoothstep(3.2, 0.0, abs(dist - ringR));
            float ang = atan(p.y, p.x);
            float normAng = fract((ang + 1.5707963) / 6.2831853);
            float filled = step(normAng, max(0.02, prog));
            float segs = step(0.14, fract(normAng * 12.0));
            float ring = ringBand * segs * mix(0.20, 1.0, filled);

            // Outer shimmer wave when mutually locked
            float waveR = ringR + fract(uTime * 0.8) * uRadius * 0.7;
            float lockWave = uLocked * smoothstep(3.0, 0.0, abs(dist - waveR)) * (1.0 - fract(uTime * 0.8)) * 0.65;

            float3 col = mix(uCyan.rgb, uAmber.rgb, clamp(prog * 0.65 + uLocked * 0.35, 0.0, 1.0)) * (bracket + bloom + ring)
                       + uCyan.rgb * lockWave;
            float alpha = clamp(bracket * 0.96 + bloom * 0.45 + ring * 0.92 + lockWave, 0.0, 1.0);
            return half4(half3(col * alpha), half(alpha));
        }
    """

    const val SOPHON_BEAM_ARC_AGSL: String = """
        uniform float2 uResolution;
        uniform float2 uStart;
        uniform float2 uControl;
        uniform float2 uEnd;
        uniform float uTime;
        uniform float uProgress;
        uniform float4 uCyan;
        uniform float4 uAmber;

        half4 main(float2 fragCoord) {
            float minDist = 1e6;
            float bestT = 0.0;

            float2 prev = uStart;
            for (int i = 1; i <= 26; i++) {
                float t = float(i) / 26.0;
                float inv = 1.0 - t;
                float2 curr = inv * inv * uStart + 2.0 * inv * t * uControl + t * t * uEnd;

                float2 pa = fragCoord - prev;
                float2 ba = curr - prev;
                float denom = max(dot(ba, ba), 0.0001);
                float h = clamp(dot(pa, ba) / denom, 0.0, 1.0);
                float d = length(pa - ba * h);
                if (d < minDist) {
                    minDist = d;
                    bestT = mix(float(i - 1) / 26.0, t, h);
                }
                prev = curr;
            }

            float activeMask = smoothstep(uProgress + 0.08, uProgress - 0.02, bestT);
            float core = smoothstep(3.6, 0.6, minDist) * mix(0.28, 1.0, activeMask);
            float halo = exp(-minDist * 0.13) * 0.58 * mix(0.25, 1.0, activeMask);

            // 3 traveling glowing Sophon data packets racing along the arc
            float p1 = exp(-pow(fract(bestT - uTime * 1.15) - 0.5, 2.0) * 110.0);
            float p2 = exp(-pow(fract(bestT - uTime * 1.15 + 0.33) - 0.5, 2.0) * 110.0);
            float p3 = exp(-pow(fract(bestT - uTime * 1.15 + 0.66) - 0.5, 2.0) * 110.0);
            float packets = (p1 + p2 + p3) * exp(-minDist * 0.18);

            float3 col = mix(uCyan.rgb, uAmber.rgb, clamp(bestT * 0.85 + packets * 0.5, 0.0, 1.0));
            float energy = clamp(core + halo + packets * 1.15, 0.0, 1.0);
            return half4(half3(col * energy), half(energy));
        }
    """
}

@Composable
fun KiroshiRadarOpticsLayer(
    timeSec: Float,
    lockTargetNormalized: Offset?,
    lockProgress: Float,
    isLocked: Boolean,
    beamActive: Boolean,
    beamTargetNormalized: Offset?,
    beamProgress: Float,
    modifier: Modifier = Modifier,
) {
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
        KiroshiRadarAgslApi33(
            timeSec = timeSec,
            lockTargetNormalized = lockTargetNormalized,
            lockProgress = lockProgress,
            isLocked = isLocked,
            beamActive = beamActive,
            beamTargetNormalized = beamTargetNormalized,
            beamProgress = beamProgress,
            modifier = modifier,
        )
    } else {
        KiroshiRadarCanvasFallback(
            timeSec = timeSec,
            lockTargetNormalized = lockTargetNormalized,
            lockProgress = lockProgress,
            isLocked = isLocked,
            beamActive = beamActive,
            beamTargetNormalized = beamTargetNormalized,
            beamProgress = beamProgress,
            modifier = modifier,
        )
    }
}

@RequiresApi(Build.VERSION_CODES.TIRAMISU)
@Composable
private fun KiroshiRadarAgslApi33(
    timeSec: Float,
    lockTargetNormalized: Offset?,
    lockProgress: Float,
    isLocked: Boolean,
    beamActive: Boolean,
    beamTargetNormalized: Offset?,
    beamProgress: Float,
    modifier: Modifier = Modifier,
) {
    val radarShader = remember { RuntimeShader(SophonAgslShaders.RADAR_SWEEP_AGSL) }
    val lockShader = remember { RuntimeShader(SophonAgslShaders.KIROSHI_LOCK_RING_AGSL) }
    val beamShader = remember { RuntimeShader(SophonAgslShaders.SOPHON_BEAM_ARC_AGSL) }
    val cyan = GazeDropPalette.KiroshiCyan
    val amber = GazeDropPalette.SophonAmber

    Canvas(modifier = modifier.fillMaxSize()) {
        if (size.width <= 1f || size.height <= 1f) return@Canvas

        radarShader.setFloatUniform("uResolution", size.width, size.height)
        radarShader.setFloatUniform("uTime", timeSec)
        radarShader.setFloatUniform("uCyan", cyan.red, cyan.green, cyan.blue, 1f)
        radarShader.setFloatUniform("uAmber", amber.red, amber.green, amber.blue, 1f)
        drawRect(brush = ShaderBrush(radarShader), size = size)

        if (lockTargetNormalized != null && (lockProgress > 0.01f || isLocked)) {
            val center = Offset(lockTargetNormalized.x * size.width, lockTargetNormalized.y * size.height)
            val rad = (min(size.width, size.height) * 0.125f).coerceIn(46f, 88f)
            lockShader.setFloatUniform("uResolution", size.width, size.height)
            lockShader.setFloatUniform("uCenter", center.x, center.y)
            lockShader.setFloatUniform("uTime", timeSec)
            lockShader.setFloatUniform("uProgress", if (isLocked) 1f else lockProgress.coerceIn(0f, 1f))
            lockShader.setFloatUniform("uLocked", if (isLocked) 1f else 0f)
            lockShader.setFloatUniform("uRadius", rad)
            lockShader.setFloatUniform("uCyan", cyan.red, cyan.green, cyan.blue, 1f)
            lockShader.setFloatUniform("uAmber", amber.red, amber.green, amber.blue, 1f)
            drawRect(brush = ShaderBrush(lockShader), size = size)
        }

        if ((beamActive || isLocked) && beamTargetNormalized != null) {
            val start = Offset(size.width * 0.5f, size.height * 0.88f)
            val end = Offset(beamTargetNormalized.x * size.width, beamTargetNormalized.y * size.height)
            val curveOffset = if (end.x < start.x) -size.width * 0.14f else size.width * 0.14f
            val control = Offset(
                x = (start.x + end.x) * 0.5f + curveOffset,
                y = min(start.y, end.y) - size.height * 0.12f,
            )
            beamShader.setFloatUniform("uResolution", size.width, size.height)
            beamShader.setFloatUniform("uStart", start.x, start.y)
            beamShader.setFloatUniform("uControl", control.x, control.y)
            beamShader.setFloatUniform("uEnd", end.x, end.y)
            beamShader.setFloatUniform("uTime", timeSec)
            beamShader.setFloatUniform("uProgress", if (beamActive) beamProgress.coerceIn(0.08f, 1f) else 1f)
            beamShader.setFloatUniform("uCyan", cyan.red, cyan.green, cyan.blue, 1f)
            beamShader.setFloatUniform("uAmber", amber.red, amber.green, amber.blue, 1f)
            drawRect(brush = ShaderBrush(beamShader), size = size)
        }
    }
}

@Composable
private fun KiroshiRadarCanvasFallback(
    timeSec: Float,
    lockTargetNormalized: Offset?,
    lockProgress: Float,
    isLocked: Boolean,
    beamActive: Boolean,
    beamTargetNormalized: Offset?,
    beamProgress: Float,
    modifier: Modifier = Modifier,
) {
    val cyan = GazeDropPalette.KiroshiCyan
    val amber = GazeDropPalette.SophonAmber

    Canvas(modifier = modifier.fillMaxSize()) {
        val center = Offset(size.width * 0.5f, size.height * 0.52f)
        val maxR = min(size.width, size.height) * 0.44f

        for (frac in listOf(0.34f, 0.66f, 0.98f)) {
            drawCircle(
                color = cyan.copy(alpha = 0.28f),
                radius = maxR * frac,
                center = center,
                style = Stroke(width = 2f),
            )
        }
        val sweepAng = (timeSec * 1.15f) % (2f * PI.toFloat())
        val sweepEnd = Offset(center.x + cos(sweepAng) * maxR, center.y + sin(sweepAng) * maxR)
        drawLine(cyan.copy(alpha = 0.7f), center, sweepEnd, strokeWidth = 3f, cap = StrokeCap.Round)

        if (lockTargetNormalized != null && (lockProgress > 0.01f || isLocked)) {
            val lc = Offset(lockTargetNormalized.x * size.width, lockTargetNormalized.y * size.height)
            val rad = (min(size.width, size.height) * 0.12f).coerceIn(44f, 84f)
            val p = if (isLocked) 1f else lockProgress.coerceIn(0f, 1f)
            val boxHalf = rad * (1.5f - 0.48f * p)
            val arm = boxHalf * 0.46f
            val color = if (isLocked) amber else cyan
            listOf(
                Triple(Offset(lc.x - boxHalf, lc.y - boxHalf), 1f, 1f),
                Triple(Offset(lc.x + boxHalf, lc.y - boxHalf), -1f, 1f),
                Triple(Offset(lc.x - boxHalf, lc.y + boxHalf), 1f, -1f),
                Triple(Offset(lc.x + boxHalf, lc.y + boxHalf), -1f, -1f),
            ).forEach { (origin, dx, dy) ->
                drawLine(color, origin, Offset(origin.x + dx * arm, origin.y), strokeWidth = 3.5f, cap = StrokeCap.Round)
                drawLine(color, origin, Offset(origin.x, origin.y + dy * arm), strokeWidth = 3.5f, cap = StrokeCap.Round)
            }
            drawCircle(
                color = color.copy(alpha = 0.85f),
                radius = rad * 0.78f,
                center = lc,
                style = Stroke(width = 3f),
            )
        }

        if ((beamActive || isLocked) && beamTargetNormalized != null) {
            val start = Offset(size.width * 0.5f, size.height * 0.88f)
            val end = Offset(beamTargetNormalized.x * size.width, beamTargetNormalized.y * size.height)
            val ctrl = Offset((start.x + end.x) * 0.5f, min(start.y, end.y) - size.height * 0.12f)
            val path = Path().apply {
                moveTo(start.x, start.y)
                quadraticTo(ctrl.x, ctrl.y, end.x, end.y)
            }
            drawPath(
                path = path,
                brush = Brush.linearGradient(listOf(cyan, amber), start = start, end = end),
                style = Stroke(width = 4.5f, cap = StrokeCap.Round),
                alpha = if (beamActive) 0.95f else 0.55f,
            )
            val t = ((timeSec * 1.1f) % 1f + 1f) % 1f
            val inv = 1f - t
            val pkt = Offset(
                inv * inv * start.x + 2f * inv * t * ctrl.x + t * t * end.x,
                inv * inv * start.y + 2f * inv * t * ctrl.y + t * t * end.y,
            )
            drawCircle(Color.White, radius = 6f, center = pkt)
            if (beamProgress > 0f) {
                drawCircle(amber, radius = 9f, center = pkt, alpha = 0.5f)
            }
        }
    }
}
