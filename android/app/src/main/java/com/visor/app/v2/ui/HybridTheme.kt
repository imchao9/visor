package com.visor.app.v2.ui

import android.content.Context
import android.os.Build
import android.os.VibrationEffect
import android.os.Vibrator
import android.os.VibratorManager
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp

/**
 * Visor Hybrid A+B Design Tokens:
 * Obsidian Optics (Leica Viewfinder AMOLED dark precision)
 * + Liquid Glass (iridescent spatial voice edge glow for Skydive).
 */
object HybridColors {
    val PitchBlack = Color(0xFF000000)
    val StudioCharcoal = Color(0xFF07080A)
    val ObsidianDrawer = Color(0xEB0B0C0E)
    val ObsidianSurface = Color(0xFF14161A)
    val ObsidianElevated = Color(0xFF1C1F25)
    val HairlineBorder = Color(0x1EFFFFFF)
    val HairlineStrong = Color(0x33FFFFFF)

    val PureWhite = Color(0xFFF5F6F8)
    val MutedSilver = Color(0xFF9399A6)
    val DimSlate = Color(0xFF5D6370)

    val LeicaRed = Color(0xFFE53935)
    val LeicaRedSoft = Color(0x33E53935)
    val LiveEmerald = Color(0xFF22C55E)
    val AmberSignal = Color(0xFFFF7A30)

    // Liquid Glass voice edge spectrum (amber -> rose -> violet -> cyan -> amber)
    val LiquidSpectrum = listOf(
        Color(0xFFFF6B35),
        Color(0xFFF43F5E),
        Color(0xFFA855F7),
        Color(0xFF38BDF8),
        Color(0xFFFF6B35)
    )
}

object HybridTypography {
    val DisplayTitle = TextStyle(
        fontFamily = FontFamily.SansSerif,
        fontWeight = FontWeight.Medium,
        fontSize = 24.sp,
        letterSpacing = (-0.4).sp,
        color = HybridColors.PureWhite
    )

    val TelemetryMono = TextStyle(
        fontFamily = FontFamily.Monospace,
        fontWeight = FontWeight.Medium,
        fontSize = 11.sp,
        letterSpacing = 1.2.sp,
        fontFeatureSettings = "tnum",
        color = HybridColors.MutedSilver
    )

    val SegmentLabel = TextStyle(
        fontFamily = FontFamily.SansSerif,
        fontWeight = FontWeight.Medium,
        fontSize = 13.sp,
        letterSpacing = 0.1.sp,
        color = HybridColors.PureWhite
    )

    val TileLabel = TextStyle(
        fontFamily = FontFamily.SansSerif,
        fontWeight = FontWeight.Normal,
        fontSize = 11.sp,
        letterSpacing = 0.2.sp,
        color = HybridColors.MutedSilver
    )

    val Whisper = TextStyle(
        fontFamily = FontFamily.SansSerif,
        fontWeight = FontWeight.Medium,
        fontSize = 12.sp,
        letterSpacing = 0.3.sp,
        color = HybridColors.PureWhite
    )
}

private val HybridDarkScheme = darkColorScheme(
    primary = HybridColors.PureWhite,
    onPrimary = HybridColors.PitchBlack,
    secondary = HybridColors.LeicaRed,
    onSecondary = HybridColors.PureWhite,
    background = HybridColors.PitchBlack,
    onBackground = HybridColors.PureWhite,
    surface = HybridColors.ObsidianDrawer,
    onSurface = HybridColors.PureWhite,
    surfaceVariant = HybridColors.ObsidianSurface,
    onSurfaceVariant = HybridColors.MutedSilver,
    outline = HybridColors.HairlineBorder
)

@Composable
fun VisorHybridTheme(content: @Composable () -> Unit) {
    MaterialTheme(
        colorScheme = HybridDarkScheme,
        typography = Typography(),
        content = content
    )
}

/**
 * Tactile micro-feedback tuned for flagship X-axis linear motors (e.g. Xiaomi 15 Ultra).
 */
object HybridHaptics {
    private fun vibrator(context: Context): Vibrator? = runCatching {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            val vm = context.getSystemService(Context.VIBRATOR_MANAGER_SERVICE) as? VibratorManager
            vm?.defaultVibrator
        } else {
            @Suppress("DEPRECATION")
            context.getSystemService(Context.VIBRATOR_SERVICE) as? Vibrator
        }
    }.getOrNull()

    fun tick(context: Context) {
        val vib = vibrator(context) ?: return
        runCatching {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                vib.vibrate(VibrationEffect.createPredefined(VibrationEffect.EFFECT_TICK))
            } else {
                @Suppress("DEPRECATION")
                vib.vibrate(8L)
            }
        }
    }

    fun click(context: Context) {
        val vib = vibrator(context) ?: return
        runCatching {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                vib.vibrate(VibrationEffect.createPredefined(VibrationEffect.EFFECT_CLICK))
            } else {
                @Suppress("DEPRECATION")
                vib.vibrate(14L)
            }
        }
    }

    fun connectSnap(context: Context) {
        val vib = vibrator(context) ?: return
        runCatching {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                vib.vibrate(VibrationEffect.createPredefined(VibrationEffect.EFFECT_DOUBLE_CLICK))
            } else {
                @Suppress("DEPRECATION")
                vib.vibrate(20L)
            }
        }
    }

    fun voiceStart(context: Context) {
        val vib = vibrator(context) ?: return
        runCatching {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                vib.vibrate(VibrationEffect.createPredefined(VibrationEffect.EFFECT_HEAVY_CLICK))
            } else {
                @Suppress("DEPRECATION")
                vib.vibrate(18L)
            }
        }
    }
}
