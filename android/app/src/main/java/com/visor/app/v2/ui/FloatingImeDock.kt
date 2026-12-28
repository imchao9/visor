package com.visor.app.v2.ui

import android.view.inputmethod.EditorInfo
import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.waitForUpOrCancellation
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.KeyboardReturn
import androidx.compose.material.icons.automirrored.rounded.Send
import androidx.compose.material.icons.rounded.GraphicEq
import androidx.compose.material.icons.rounded.KeyboardHide
import androidx.compose.material3.Icon
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.InterceptPlatformTextInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.PlatformTextInputMethodRequest
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

private const val SENTINEL = "\u200B"

/**
 * Razor-thin (~42dp) floating keyboard & Skydive command bar pinned flush above Xiaomi's soft keyboard:
 * - Uses WindowInsets.ime.union(WindowInsets.navigationBars) so there is ZERO wasted gap below the bar.
 * - Forces IME_FLAG_NO_FULLSCREEN | IME_FLAG_NO_EXTRACT_UI so landscape soft keyboards NEVER hijack the screen.
 * - Collapses Mac quick-keys (Esc / Tab / ⌘C / ⌘V / Backspace / Arrows) behind a 1-tap `⌘` chip by default.
 * - Auto-dismisses cleanly when the user hides the system keyboard (never gets stuck as a zombie bar).
 */
@OptIn(ExperimentalComposeUiApi::class, ExperimentalFoundationApi::class)
@Composable
fun FloatingImeDock(
    skydiveTarget: Boolean,
    focusTrigger: Long,
    onToggleTarget: () -> Unit,
    onOpenMac: () -> Unit,
    onSendTextToMac: (String, Boolean) -> Unit,
    skyEngine: String,
    onSelectSky: (String) -> Unit,
    onSendTextToSkydive: (String) -> Boolean,
    onSendKey: (String) -> Unit,
    onSendHotkey: (String) -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier
) {
    val context = LocalContext.current
    val density = LocalDensity.current
    val keyboardController = LocalSoftwareKeyboardController.current
    val focusRequester = remember { FocusRequester() }
    var showShortcutStrip by remember { mutableStateOf(false) }
    var field by remember {
        mutableStateOf(TextFieldValue(SENTINEL, selection = TextRange(SENTINEL.length)))
    }

    // Reliably focus & summon Android soft keyboard whenever opened or re-triggered
    LaunchedEffect(focusTrigger) {
        delay(55L)
        runCatching { focusRequester.requestFocus() }
        keyboardController?.show()
    }

    // Debounced sync with system keyboard hide arrow (eliminates HyperOS IME animation bounce!)
    val imeBottomPx = WindowInsets.ime.getBottom(density)
    var hasSeenImeOpen by remember { mutableStateOf(false) }
    LaunchedEffect(imeBottomPx) {
        if (imeBottomPx > 140) {
            delay(260L)
            hasSeenImeOpen = true
        } else if (imeBottomPx == 0 && hasSeenImeOpen) {
            delay(260L)
            onDismiss()
        }
    }

    BackHandler(enabled = true) {
        keyboardController?.hide()
        onDismiss()
    }

    fun submitCurrent(alsoSendEnter: Boolean) {
        val raw = field.text.replace(SENTINEL, "")
        if (raw.isEmpty()) {
            if (!skydiveTarget) {
                onSendKey("return")
                HybridHaptics.tick(context)
            }
            return
        }
        if (skydiveTarget) {
            if (!onSendTextToSkydive(raw)) return
        } else {
            onSendTextToMac(raw, alsoSendEnter)
        }
        field = TextFieldValue(SENTINEL, selection = TextRange(SENTINEL.length))
        HybridHaptics.tick(context)
    }

    Column(
        modifier = modifier
            .fillMaxWidth()
            .windowInsetsPadding(WindowInsets.ime.union(WindowInsets.navigationBars))
            .windowInsetsPadding(WindowInsets.displayCutout.only(WindowInsetsSides.Horizontal))
            .background(Color(0xDE0B0C0E))
            .border(width = 0.5.dp, color = HybridColors.HairlineStrong)
            .padding(horizontal = 8.dp, vertical = 5.dp),
        verticalArrangement = Arrangement.spacedBy(5.dp)
    ) {
        // Optional collapsible Mac shortcut strip (collapsed by default to save vertical screen space!)
        AnimatedVisibility(
            visible = showShortcutStrip && !skydiveTarget,
            enter = expandVertically() + fadeIn(),
            exit = shrinkVertically() + fadeOut()
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(5.dp),
                verticalAlignment = Alignment.CenterVertically
            ) {
                QuickKeyChip("⏹ 打断") {
                    HybridHaptics.click(context)
                    onSendKey("escape")
                }
                QuickKeyChip("⏎ 发送") {
                    HybridHaptics.tick(context)
                    onSendKey("return")
                }
                QuickKeyChip("⇧⏎ 换行") {
                    HybridHaptics.tick(context)
                    onSendHotkey("shift+return")
                }
                RepeatableQuickKeyChip("⌫") {
                    onSendKey("backspace")
                }
                QuickKeyChip("Tab") {
                    HybridHaptics.tick(context)
                    onSendKey("tab")
                }
                QuickKeyChip("⌘C") {
                    HybridHaptics.tick(context)
                    onSendHotkey("cmd+c")
                }
                QuickKeyChip("⌘V") {
                    HybridHaptics.tick(context)
                    onSendHotkey("cmd+v")
                }
                QuickKeyChip("⌘Z") {
                    HybridHaptics.tick(context)
                    onSendHotkey("cmd+z")
                }
                RepeatableQuickKeyChip("←") { onSendKey("left") }
                RepeatableQuickKeyChip("→") { onSendKey("right") }
                RepeatableQuickKeyChip("↑") { onSendKey("up") }
                RepeatableQuickKeyChip("↓") { onSendKey("down") }
            }
        }

        // Single ultra-slim row (~34dp): [Mac/Sky] [1..3 line input] [⌘] [Send/⏎] [Hide]
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.Bottom,
            horizontalArrangement = Arrangement.spacedBy(6.dp)
        ) {
            // Compact target pill: Mac vs Skydive
            Row(
                modifier = Modifier
                    .height(32.dp)
                    .clip(RoundedCornerShape(8.dp))
                    .background(if (skydiveTarget) HybridColors.LeicaRedSoft else HybridColors.ObsidianSurface)
                    .border(
                        1.dp,
                        if (skydiveTarget) HybridColors.LeicaRed else HybridColors.HairlineBorder,
                        RoundedCornerShape(8.dp)
                    )
                    .clickable {
                        HybridHaptics.tick(context)
                        onToggleTarget()
                    }
                    .padding(horizontal = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(3.dp)
            ) {
                Text(
                    text = if (!skydiveTarget) "Mac" else if (skyEngine == "mini") "🔴 MiniSky" else "🔴 OpenAI Sky",
                    color = HybridColors.PureWhite,
                    fontSize = 11.5.sp,
                    fontWeight = FontWeight.Medium
                )
            }

            if (skydiveTarget) {
                Text("⇄", Modifier.clip(RoundedCornerShape(8.dp)).background(HybridColors.LeicaRedSoft)
                    .clickable { onSelectSky(if (skyEngine == "mini") "openai" else "mini") }
                    .padding(horizontal = 8.dp, vertical = 5.dp), color = HybridColors.PureWhite)
            }
            // Compact auto-growing input (1..3 lines, NEVER triggers fullscreen extract IME in landscape!)
            InterceptPlatformTextInput(
                interceptor = { request, nextHandler ->
                    val wrapped = PlatformTextInputMethodRequest { outAttributes ->
                        val ic = request.createInputConnection(outAttributes)
                        outAttributes.imeOptions = outAttributes.imeOptions or
                            EditorInfo.IME_FLAG_NO_FULLSCREEN or
                            EditorInfo.IME_FLAG_NO_EXTRACT_UI
                        ic
                    }
                    nextHandler.startInputMethod(wrapped)
                }
            ) {
                Box(
                    modifier = Modifier
                        .weight(1f)
                        .heightIn(min = 32.dp, max = 68.dp)
                        .clip(RoundedCornerShape(9.dp))
                        .background(HybridColors.ObsidianSurface)
                        .border(1.dp, HybridColors.HairlineBorder, RoundedCornerShape(9.dp))
                        .clickable {
                            runCatching { focusRequester.requestFocus() }
                            keyboardController?.show()
                        }
                        .padding(horizontal = 10.dp, vertical = 6.dp),
                    contentAlignment = Alignment.CenterStart
                ) {
                    val visibleText = field.text.replace(SENTINEL, "")
                    if (visibleText.isEmpty()) {
                        Text(
                            text = if (skydiveTarget) (if (skyEngine == "mini") "发文字指令给 MiniSkydive…" else "发文字指令给 OpenAI Skydive…") else "输入文字，退格删字...",
                            color = HybridColors.DimSlate,
                            fontSize = 12.5.sp,
                            maxLines = 1
                        )
                    }
                    BasicTextField(
                        value = field,
                        onValueChange = { next ->
                            if (next.text.isEmpty()) {
                                if (!skydiveTarget) {
                                    onSendKey("backspace")
                                    HybridHaptics.tick(context)
                                }
                                field = TextFieldValue(SENTINEL, selection = TextRange(SENTINEL.length))
                            } else if (!next.text.startsWith(SENTINEL)) {
                                val cleaned = SENTINEL + next.text.replace(SENTINEL, "")
                                field = next.copy(
                                    text = cleaned,
                                    selection = TextRange(cleaned.length)
                                )
                            } else {
                                field = next
                            }
                        },
                        singleLine = false,
                        minLines = 1,
                        maxLines = 3,
                        cursorBrush = SolidColor(if (skydiveTarget) HybridColors.LeicaRed else HybridColors.PureWhite),
                        textStyle = TextStyle(
                            color = HybridColors.PureWhite,
                            fontSize = 13.5.sp,
                            lineHeight = 18.sp
                        ),
                        keyboardOptions = KeyboardOptions(imeAction = if (skydiveTarget) ImeAction.Send else ImeAction.Default),
                        keyboardActions = androidx.compose.foundation.text.KeyboardActions(onSend = { submitCurrent(false) }),
                        modifier = Modifier
                            .fillMaxWidth()
                            .focusRequester(focusRequester)
                    )
                }
            }

            if (!skydiveTarget) Box(
                Modifier.height(32.dp).clip(RoundedCornerShape(8.dp))
                    .background(HybridColors.ObsidianElevated)
                    .clickable {
                        keyboardController?.hide()
                        HybridHaptics.tick(context)
                        onOpenMac()
                    }.padding(horizontal = 6.dp),
                contentAlignment = Alignment.Center
            ) {
                Text("全键", color = HybridColors.AmberSignal, fontSize = 11.sp, maxLines = 1)
            }

            // Collapsible Mac shortcut strip toggle (`⌘`)
            if (!skydiveTarget) Box(
                modifier = Modifier
                    .size(32.dp)
                    .clip(RoundedCornerShape(8.dp))
                    .background(if (showShortcutStrip) HybridColors.ObsidianElevated else HybridColors.ObsidianSurface)
                    .border(
                        1.dp,
                        if (showShortcutStrip) HybridColors.PureWhite else HybridColors.HairlineBorder,
                        RoundedCornerShape(8.dp)
                    )
                    .clickable {
                        HybridHaptics.tick(context)
                        showShortcutStrip = !showShortcutStrip
                    },
                contentAlignment = Alignment.Center
            ) {
                Text(
                    text = "⌘",
                    color = if (showShortcutStrip) HybridColors.PureWhite else HybridColors.MutedSilver,
                    fontSize = 13.sp,
                    fontWeight = FontWeight.Medium
                )
            }

            // Smart Send / Enter / Interrupt button:
            // - With text: tap = type + Enter (send immediately!), long-press = type only (no Enter)
            // - Empty box: tap = Enter (⏎), long-press = Esc (interrupt/stop generation!)
            val hasTypedText = field.text.replace(SENTINEL, "").isNotEmpty()
            Box(
                modifier = Modifier
                    .size(32.dp)
                    .clip(RoundedCornerShape(8.dp))
                    .background(if (skydiveTarget) HybridColors.LeicaRed else HybridColors.PureWhite)
                    .combinedClickable(
                        onClick = { submitCurrent(alsoSendEnter = true) },
                        onLongClick = {
                            if (hasTypedText) {
                                submitCurrent(alsoSendEnter = false)
                            } else {
                                HybridHaptics.click(context)
                                onSendKey("escape")
                            }
                        }
                    ),
                contentAlignment = Alignment.Center
            ) {
                Icon(
                    imageVector = if (!hasTypedText && !skydiveTarget) {
                        Icons.AutoMirrored.Rounded.KeyboardReturn
                    } else {
                        Icons.AutoMirrored.Rounded.Send
                    },
                    contentDescription = if (hasTypedText) "发送" else "回车/长按打断",
                    tint = if (skydiveTarget) HybridColors.PureWhite else HybridColors.PitchBlack,
                    modifier = Modifier.size(15.dp)
                )
            }

            // Hide keyboard dock
            Box(
                modifier = Modifier
                    .size(30.dp)
                    .clip(CircleShape)
                    .background(HybridColors.ObsidianSurface)
                    .border(1.dp, HybridColors.HairlineBorder, CircleShape)
                    .clickable {
                        HybridHaptics.tick(context)
                        keyboardController?.hide()
                        onDismiss()
                    },
                contentAlignment = Alignment.Center
            ) {
                Icon(
                    imageVector = Icons.Rounded.KeyboardHide,
                    contentDescription = "收起键盘",
                    tint = HybridColors.MutedSilver,
                    modifier = Modifier.size(14.dp)
                )
            }
        }
    }
}

@Composable
private fun QuickKeyChip(
    label: String,
    onClick: () -> Unit
) {
    Surface(
        shape = RoundedCornerShape(6.dp),
        color = HybridColors.ObsidianSurface,
        border = BorderStroke(1.dp, HybridColors.HairlineBorder),
        modifier = Modifier.clickable(onClick = onClick)
    ) {
        Text(
            text = label,
            style = HybridTypography.TelemetryMono.copy(
                color = HybridColors.PureWhite,
                fontSize = 10.5.sp,
                letterSpacing = 0.3.sp
            ),
            modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp)
        )
    }
}

/**
 * Hardware-style key repeat chip (Backspace & Arrow keys):
 * fires immediately on press, pauses 320ms, then repeats smoothly every 55ms while held!
 */
@Composable
private fun RepeatableQuickKeyChip(
    label: String,
    onTrigger: () -> Unit
) {
    val context = LocalContext.current
    var pressed by remember { mutableStateOf(false) }

    Surface(
        shape = RoundedCornerShape(6.dp),
        color = if (pressed) HybridColors.ObsidianElevated else HybridColors.ObsidianSurface,
        border = BorderStroke(1.dp, if (pressed) HybridColors.HairlineStrong else HybridColors.HairlineBorder),
        modifier = Modifier.pointerInput(onTrigger) {
            coroutineScope {
                awaitEachGesture {
                    awaitFirstDown(requireUnconsumed = false)
                    pressed = true
                    HybridHaptics.tick(context)
                    onTrigger()
                    val repeatJob = launch {
                        delay(320L)
                        while (true) {
                            onTrigger()
                            delay(55L)
                        }
                    }
                    try {
                        waitForUpOrCancellation()
                    } finally {
                        repeatJob.cancel()
                        pressed = false
                    }
                }
            }
        }
    ) {
        Text(
            text = label,
            style = HybridTypography.TelemetryMono.copy(
                color = HybridColors.PureWhite,
                fontSize = 10.5.sp,
                letterSpacing = 0.3.sp
            ),
            modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp)
        )
    }
}
