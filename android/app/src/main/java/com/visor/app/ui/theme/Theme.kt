package com.visor.app.ui.theme

import android.app.Activity
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.platform.LocalView
import androidx.core.view.WindowCompat

/**
 * Visor "Paper & Carbon" Design System (Alabaster Light + Obsidian Dark)
 * Accent: Kinetic Vermilion (#E85D2A) — warm, decisive, zero generic AI-purple clutter.
 */
data class VisorPalette(
    val isDark: Boolean,
    val canvasBg: Color,
    val cardBg: Color,
    val cardBorder: Color,
    val surfaceMuted: Color,
    val navBg: Color,
    val primary: Color,
    val primarySoft: Color,
    val inkButtonBg: Color,
    val inkButtonFg: Color,
    val textPrimary: Color,
    val textSecondary: Color,
    val textMuted: Color,
    val emerald: Color,
    val emeraldSoft: Color,
    val amber: Color,
    val amberSoft: Color,
    val coral: Color,
    val coralSoft: Color,
    val offline: Color,
    val terminalBg: Color,
    val terminalText: Color
)

private val LightPalette = VisorPalette(
    isDark = false,
    canvasBg = Color(0xFFF7F6F3),      // Warm Alabaster Paper
    cardBg = Color(0xFFFFFFFF),        // Pure Crisp Card
    cardBorder = Color(0xFFE9E6DF),    // Warm Stone Hairline
    surfaceMuted = Color(0xFFF0EEE9),  // Soft Input / Pill Fill
    navBg = Color(0xFFFCFBF9),         // Subtle Warm Nav Surface
    primary = Color(0xFFE85D2A),       // Kinetic Vermilion Accent
    primarySoft = Color(0xFFFCEEE8),   // Soft Apricot Tint
    inkButtonBg = Color(0xFF151619),   // Obsidian Carbon CTA
    inkButtonFg = Color(0xFFFFFFFF),
    textPrimary = Color(0xFF151619),   // Deep Carbon Ink
    textSecondary = Color(0xFF63656E), // Neutral Graphite
    textMuted = Color(0xFF9B9DA6),
    emerald = Color(0xFF15803D),
    emeraldSoft = Color(0xFFE7F5EC),
    amber = Color(0xFFB45309),
    amberSoft = Color(0xFFFEF3C7),
    coral = Color(0xFFDC2626),
    coralSoft = Color(0xFFFEE2E2),
    offline = Color(0xFFA1A1AA),
    terminalBg = Color(0xFF111317),
    terminalText = Color(0xFFE5E7EB)
)

private val DarkPalette = VisorPalette(
    isDark = true,
    canvasBg = Color(0xFF0E0F12),      // Deep OLED Obsidian
    cardBg = Color(0xFF17191E),        // Elevated Carbon Card
    cardBorder = Color(0xFF262932),    // Crisp Graphite Hairline
    surfaceMuted = Color(0xFF20232B),  // Muted Input / Pill Fill
    navBg = Color(0xFF121419),         // Subtle Dark Nav Bar
    primary = Color(0xFFF26D3D),       // Glowing Kinetic Vermilion
    primarySoft = Color(0xFF2D1E18),   // Deep Warm Ember Tint
    inkButtonBg = Color(0xFFF3F4F6),   // Chalk White CTA
    inkButtonFg = Color(0xFF111216),
    textPrimary = Color(0xFFF3F4F6),   // Crisp Chalk Ink
    textSecondary = Color(0xFF9CA3AF),
    textMuted = Color(0xFF6B7280),
    emerald = Color(0xFF34D399),
    emeraldSoft = Color(0xFF132A21),
    amber = Color(0xFFFBBF24),
    amberSoft = Color(0xFF2E2411),
    coral = Color(0xFFF87171),
    coralSoft = Color(0xFF311819),
    offline = Color(0xFF6B7280),
    terminalBg = Color(0xFF090A0D),
    terminalText = Color(0xFFE5E7EB)
)

val LocalVisorColors = staticCompositionLocalOf { LightPalette }

object VisorTheme {
    val colors: VisorPalette
        @Composable
        get() = LocalVisorColors.current
}

// Keep alias object for minimal friction while dynamically reading current theme
object VisorColors {
    val CanvasBg: Color @Composable get() = LocalVisorColors.current.canvasBg
    val CardBg: Color @Composable get() = LocalVisorColors.current.cardBg
    val CardBorder: Color @Composable get() = LocalVisorColors.current.cardBorder
    val SurfaceMuted: Color @Composable get() = LocalVisorColors.current.surfaceMuted
    val NavBg: Color @Composable get() = LocalVisorColors.current.navBg
    val Primary: Color @Composable get() = LocalVisorColors.current.primary
    val PrimarySoft: Color @Composable get() = LocalVisorColors.current.primarySoft
    val InkButtonBg: Color @Composable get() = LocalVisorColors.current.inkButtonBg
    val InkButtonFg: Color @Composable get() = LocalVisorColors.current.inkButtonFg
    val TextPrimary: Color @Composable get() = LocalVisorColors.current.textPrimary
    val TextSecondary: Color @Composable get() = LocalVisorColors.current.textSecondary
    val TextMuted: Color @Composable get() = LocalVisorColors.current.textMuted
    val Emerald: Color @Composable get() = LocalVisorColors.current.emerald
    val EmeraldSoft: Color @Composable get() = LocalVisorColors.current.emeraldSoft
    val Amber: Color @Composable get() = LocalVisorColors.current.amber
    val AmberSoft: Color @Composable get() = LocalVisorColors.current.amberSoft
    val Coral: Color @Composable get() = LocalVisorColors.current.coral
    val CoralSoft: Color @Composable get() = LocalVisorColors.current.coralSoft
    val Offline: Color @Composable get() = LocalVisorColors.current.offline
    val TerminalBg: Color @Composable get() = LocalVisorColors.current.terminalBg
    val TerminalText: Color @Composable get() = LocalVisorColors.current.terminalText
}

@Composable
fun VisorTheme(
    darkTheme: Boolean = isSystemInDarkTheme(),
    content: @Composable () -> Unit
) {
    val palette = if (darkTheme) DarkPalette else LightPalette
    val colorScheme = if (darkTheme) {
        darkColorScheme(
            primary = palette.primary,
            onPrimary = Color.White,
            primaryContainer = palette.primarySoft,
            onPrimaryContainer = palette.primary,
            background = palette.canvasBg,
            onBackground = palette.textPrimary,
            surface = palette.cardBg,
            onSurface = palette.textPrimary,
            surfaceVariant = palette.surfaceMuted,
            onSurfaceVariant = palette.textSecondary,
            outline = palette.cardBorder,
            error = palette.coral
        )
    } else {
        lightColorScheme(
            primary = palette.primary,
            onPrimary = Color.White,
            primaryContainer = palette.primarySoft,
            onPrimaryContainer = palette.primary,
            background = palette.canvasBg,
            onBackground = palette.textPrimary,
            surface = palette.cardBg,
            onSurface = palette.textPrimary,
            surfaceVariant = palette.surfaceMuted,
            onSurfaceVariant = palette.textSecondary,
            outline = palette.cardBorder,
            error = palette.coral
        )
    }

    val view = LocalView.current
    if (!view.isInEditMode) {
        SideEffect {
            val window = (view.context as? Activity)?.window
            if (window != null) {
                val ctrl = WindowCompat.getInsetsController(window, view)
                ctrl.isAppearanceLightStatusBars = !darkTheme
                ctrl.isAppearanceLightNavigationBars = !darkTheme
            }
        }
    }

    CompositionLocalProvider(LocalVisorColors provides palette) {
        MaterialTheme(
            colorScheme = colorScheme,
            content = content
        )
    }
}
