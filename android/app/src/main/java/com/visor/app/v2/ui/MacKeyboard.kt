package com.visor.app.v2.ui

import android.os.SystemClock
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.LockOpen
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

@Composable
internal fun MacKeyboardShortcut() {
    Text("Mac", Modifier.semantics { contentDescription = "Mac 全键盘" },
        color = HybridColors.AmberSignal, fontSize = with(LocalDensity.current) { 11.dp.toSp() })
}

@Composable
internal fun MacKeyboard(
    onChord: (List<String>) -> Unit,
    onWake: () -> Unit,
    onSystem: () -> Unit,
    onClose: () -> Unit,
    modifier: Modifier = Modifier
) {
    val context = LocalContext.current
    var modifiers by remember { mutableStateOf(MacModifiers()) }
    BackHandler(onBack = onClose)
    BoxWithConstraints(
        modifier.fillMaxWidth()
            .background(Brush.verticalGradient(listOf(Color(0xF5202126), Color(0xFA090A0D))))
            .windowInsetsPadding(WindowInsets.navigationBars.union(WindowInsets.displayCutout)
                .only(WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom))
            .padding(horizontal = 4.dp, vertical = 2.dp)
    ) {
        val narrow = maxWidth < 592.dp // 600dp including the 4dp side gutters
        val compact = maxHeight < 228.dp
        val header = if (compact) 28.dp else 38.dp
        val rowHeight = ((maxHeight - header) / 6).coerceIn(21.dp, 62.dp)
        val density = LocalDensity.current
        val headerSize = with(density) { (if (compact) 11.dp else 12.dp).toSp() }
        Column(Modifier.align(Alignment.BottomCenter).fillMaxWidth().verticalScroll(rememberScrollState())) {
            Row(Modifier.fillMaxWidth().height(header), verticalAlignment = Alignment.CenterVertically) {
                Text("Mac · US", Modifier.padding(start = 6.dp, end = 12.dp),
                    color = HybridColors.MutedSilver, fontSize = headerSize, maxLines = 1)
                Row(Modifier.fillMaxHeight().clip(RoundedCornerShape(50))
                    .clickable(role = Role.Button) {
                        HybridHaptics.tick(context)
                        modifiers = modifiers.press("wake", SystemClock.uptimeMillis())
                        onWake()
                    }.semantics { contentDescription = "唤醒屏幕" }
                    .padding(vertical = 3.dp).fillMaxHeight()
                    .background(HybridColors.AmberSignal, RoundedCornerShape(50))
                    .padding(horizontal = 12.dp), verticalAlignment = Alignment.CenterVertically) {
                    Icon(Icons.Rounded.LockOpen, null, Modifier.size(15.dp), tint = Color.Black)
                    Text("唤醒", Modifier.padding(start = 4.dp), color = Color.Black,
                        fontSize = headerSize, fontWeight = FontWeight.Bold)
                }
                Box(Modifier.weight(1f), contentAlignment = Alignment.Center) {
                    if (narrow) Text("F1–12 ↔", color = HybridColors.MutedSilver, maxLines = 1,
                        fontSize = with(density) { 10.dp.toSp() })
                }
                Text("⇄ 系统输入法", Modifier.clickable(onClick = onSystem).padding(10.dp, 5.dp),
                    color = HybridColors.AmberSignal, fontSize = headerSize)
                Text("收起", Modifier.clickable(onClick = onClose).padding(10.dp, 5.dp),
                    color = Color.White, fontSize = headerSize)
            }
            macRows.forEachIndexed { index, row ->
                val unit = this@BoxWithConstraints.maxWidth / row.sumOf { it.units.toDouble() }.toFloat()
                @Composable fun cap(key: MacKey, width: Modifier) {
                    val size = when {
                        index == 0 -> 12.dp
                        key.label.length > 2 -> (unit * .435f).coerceIn(8.dp, 12.dp)
                        key.id == "backspace" -> 12.dp
                        else -> (unit * .59f).coerceIn(11.dp, if (compact) 13.dp else 17.dp)
                    }
                    MacKeyCap(key, modifiers.face(key), modifiers.mode(key.id),
                        size.value, compact, narrow, width) {
                        HybridHaptics.tick(context)
                        val current = modifiers
                        modifiers = current.press(key.id, SystemClock.uptimeMillis())
                        if (key.id != "caps" && key.id !in MacModifiers.modifiers) onChord(current.chord(key))
                    }
                }
                Row(Modifier.fillMaxWidth().height(rowHeight)) {
                    if (narrow && index == 0) {
                        cap(row.first(), Modifier.width(44.dp))
                        val stripWidth = this@BoxWithConstraints.maxWidth - 100.dp
                        val visible = (stripWidth / 39.dp).toInt().coerceIn(1, 12)
                        val keyWidth = (stripWidth / visible).coerceAtLeast(39.dp)
                        Row(Modifier.weight(1f).horizontalScroll(rememberScrollState())) {
                            row.subList(1, row.lastIndex).forEach { cap(it, Modifier.width(keyWidth)) }
                        }
                        cap(row.last(), Modifier.width(56.dp))
                    } else {
                        row.forEach { cap(it, Modifier.weight(it.units)) }
                    }
                }
            }
        }
    }
}

@Composable
private fun MacKeyCap(
    key: MacKey, face: String, mode: KeyMode, size: Float, compact: Boolean, narrow: Boolean,
    modifier: Modifier, onStroke: () -> Unit
) {
    var pressed by remember { mutableStateOf(false) }
    val stroke by rememberUpdatedState(onStroke)
    val accent = mode != KeyMode.Off
    val shape = RoundedCornerShape(if (compact) 4.dp else 6.dp)
    val ink = if (accent || pressed) Color(0xFF1B1207) else Color(0xFFF3F3F6)
    val fill = when {
        pressed -> Color.White
        accent -> HybridColors.AmberSignal
        key.shifted != null -> Color(0xFF35363D)
        else -> Color(0xFF24252B)
    }
    val density = LocalDensity.current
    val font = with(density) { size.dp.toSp() }
    val alternate = if (key.letter || key.shifted == null) null
        else if (face == key.label) key.shifted else key.label
    Box(
        modifier.fillMaxHeight()
            .semantics(mergeDescendants = true) {
                role = Role.Button
                contentDescription = when (key.id) {
                    "ctrl", "cmd", "alt", "shift", "backspace", "del" -> key.id
                    else -> face
                }
                stateDescription = when (mode) {
                    KeyMode.Locked -> "锁定"
                    KeyMode.Once -> "单次"
                    KeyMode.Off -> ""
                }
                onClick { stroke(); true }
            }
            .pointerInput(key.id) {
                detectTapGestures(onPress = {
                    pressed = true
                    try {
                        coroutineScope {
                            if (key.repeatable) stroke()
                            val repeat = if (key.repeatable) launch {
                                delay(385)
                                while (true) {
                                    stroke()
                                    delay(65)
                                }
                            } else null
                            try { tryAwaitRelease() } finally { repeat?.cancel() }
                        }
                    } finally { pressed = false }
                }, onTap = { pos ->
                    // Compose expands small touch targets. Only accept releases inside this cap.
                    if (!key.repeatable && pos.x >= 0 && pos.y >= 0 &&
                        pos.x < this.size.width && pos.y < this.size.height) stroke()
                })
            }
            .padding(horizontal = 1.dp, vertical = if (compact) 1.dp else 2.dp)
            .clip(shape).background(fill).border(.5.dp, Color.White.copy(alpha = .13f), shape),
        contentAlignment = Alignment.Center
    ) {
        val primary = if (alternate != null && face == key.shifted && !pressed) HybridColors.AmberSignal else ink
        val main = TextStyle(fontSize = font, fontWeight = FontWeight.SemiBold)
        val hint = TextStyle(fontSize = with(density) { (size * .69f).dp.toSp() })
        if (narrow && alternate != null) {
            Column(horizontalAlignment = Alignment.CenterHorizontally) {
                Text(face, color = primary, maxLines = 1, style = main)
                Text(alternate, color = ink.copy(alpha = .7f), maxLines = 1, style = hint)
            }
        } else {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(face, color = primary, maxLines = 1, style = main)
                if (alternate != null) Text(alternate, Modifier.padding(start = 2.dp),
                    color = ink.copy(alpha = .65f), maxLines = 1, style = hint)
            }
        }
        if (mode == KeyMode.Locked) {
            Box(Modifier.align(Alignment.TopEnd).padding(2.dp).size(3.dp)
                .background(ink, RoundedCornerShape(50)))
        }
    }
}
