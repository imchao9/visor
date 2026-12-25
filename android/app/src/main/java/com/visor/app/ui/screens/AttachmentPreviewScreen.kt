package com.visor.app.ui.screens

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color as AndroidColor
import android.graphics.pdf.PdfRenderer
import android.os.ParcelFileDescriptor
import android.widget.Toast
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectTransformGestures
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.filled.Article
import androidx.compose.material.icons.automirrored.filled.OpenInNew
import androidx.compose.material.icons.automirrored.filled.WrapText
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.CloudOff
import androidx.compose.material.icons.filled.Code
import androidx.compose.material.icons.filled.ContentCopy
import androidx.compose.material.icons.filled.Download
import androidx.compose.material.icons.filled.ErrorOutline
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.Remove
import androidx.compose.material.icons.filled.WarningAmber
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import coil.compose.AsyncImage
import com.visor.app.ui.AttachmentPreviewState
import com.visor.app.ui.components.AttachmentUiHelper
import com.visor.app.ui.components.CodeSyntaxHighlighter
import com.visor.app.ui.components.LazyVisorMarkdown
import com.visor.app.ui.components.MarkdownDensity
import com.visor.app.ui.theme.VisorColors
import com.visor.app.ui.theme.VisorTheme
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import java.io.File
import kotlin.math.roundToInt

/**
 * Dedicated full-screen attachment preview dialog floating cleanly above screens & ModalBottomSheets.
 * Preserves underlying scroll state and supports Markdown, Code/Text with line numbers & pagination,
 * pinch-zoom Images with save-to-gallery, native PdfRenderer PDFs, and external app handoff for binaries.
 */
@Composable
fun AttachmentPreviewDialog(
    preview: AttachmentPreviewState,
    resolveContentUrl: (attachmentId: String, fallbackUrl: String) -> String,
    onClose: () -> Unit,
    onRetry: () -> Unit,
    onLoadMoreText: () -> Unit,
    onSaveImageToGallery: (Context) -> Unit,
    onOpenExternally: (Context) -> Unit,
    onOpenNestedFileLink: (String) -> Unit
) {
    Dialog(
        onDismissRequest = onClose,
        properties = DialogProperties(
            usePlatformDefaultWidth = false,
            decorFitsSystemWindows = false
        )
    ) {
        AttachmentPreviewScreen(
            preview = preview,
            resolveContentUrl = resolveContentUrl,
            onClose = onClose,
            onRetry = onRetry,
            onLoadMoreText = onLoadMoreText,
            onSaveImageToGallery = onSaveImageToGallery,
            onOpenExternally = onOpenExternally,
            onOpenNestedFileLink = onOpenNestedFileLink
        )
    }
}

@Composable
fun AttachmentPreviewScreen(
    preview: AttachmentPreviewState,
    resolveContentUrl: (attachmentId: String, fallbackUrl: String) -> String,
    onClose: () -> Unit,
    onRetry: () -> Unit,
    onLoadMoreText: () -> Unit,
    onSaveImageToGallery: (Context) -> Unit,
    onOpenExternally: (Context) -> Unit,
    onOpenNestedFileLink: (String) -> Unit
) {
    val context = LocalContext.current
    val meta = preview.meta
    val displayName = meta?.name?.ifBlank { preview.target.name } ?: preview.target.name.ifBlank { "附件预览" }
    val displayMime = meta?.mimeType?.ifBlank { preview.target.mimeType } ?: preview.target.mimeType
    val displaySize = meta?.sizeBytes?.takeIf { it > 0 } ?: preview.target.sizeBytes
    val previewKind = AttachmentUiHelper.previewKindOf(
        name = displayName,
        mimeType = displayMime,
        explicitKind = meta?.previewKind?.ifBlank { preview.target.previewKind } ?: preview.target.previewKind
    )
    val language = meta?.language.orEmpty()
    val isDark = VisorTheme.colors.isDark

    var markdownRawMode by remember(preview.target.attachmentId, preview.target.url) { mutableStateOf(false) }
    var codeWrapLines by remember(preview.target.attachmentId, preview.target.url) { mutableStateOf(false) }

    Surface(
        modifier = Modifier.fillMaxSize(),
        color = VisorColors.CanvasBg
    ) {
        Column(
            modifier = Modifier
                .fillMaxSize()
                .background(VisorColors.CanvasBg)
                .statusBarsPadding()
                .navigationBarsPadding()
        ) {
            // Top App Bar
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(VisorColors.NavBg)
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 6.dp, vertical = 6.dp),
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    IconButton(onClick = onClose, modifier = Modifier.size(40.dp)) {
                        Icon(
                            imageVector = Icons.AutoMirrored.Filled.ArrowBack,
                            contentDescription = "返回",
                            tint = VisorColors.TextPrimary,
                            modifier = Modifier.size(21.dp)
                        )
                    }

                    Column(modifier = Modifier.weight(1f)) {
                        Text(
                            text = displayName,
                            fontSize = 15.5.sp,
                            fontWeight = FontWeight.SemiBold,
                            color = VisorColors.TextPrimary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis
                        )
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(6.dp)
                        ) {
                            val metaLine = buildList {
                                add(AttachmentUiHelper.typeLabel(previewKind))
                                val sz = AttachmentUiHelper.formatSize(displaySize)
                                if (sz.isNotBlank()) add(sz)
                            }.joinToString(" · ")
                            Text(
                                text = metaLine,
                                fontSize = 11.5.sp,
                                color = VisorColors.TextSecondary,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis
                            )
                            if (preview.fromCache) {
                                Row(
                                    modifier = Modifier
                                        .clip(RoundedCornerShape(999.dp))
                                        .background(VisorColors.EmeraldSoft)
                                        .padding(horizontal = 6.dp, vertical = 1.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(3.dp)
                                ) {
                                    Icon(
                                        imageVector = Icons.Default.CloudOff,
                                        contentDescription = null,
                                        tint = VisorColors.Emerald,
                                        modifier = Modifier.size(10.dp)
                                    )
                                    Text(
                                        text = "已缓存",
                                        fontSize = 9.5.sp,
                                        fontWeight = FontWeight.SemiBold,
                                        color = VisorColors.Emerald
                                    )
                                }
                            }
                            if (preview.textTruncated) {
                                Box(
                                    modifier = Modifier
                                        .clip(RoundedCornerShape(999.dp))
                                        .background(VisorColors.AmberSoft)
                                        .padding(horizontal = 6.dp, vertical = 1.dp)
                                ) {
                                    Text(
                                        text = "分段预览",
                                        fontSize = 9.5.sp,
                                        fontWeight = FontWeight.SemiBold,
                                        color = VisorColors.Amber
                                    )
                                }
                            }
                        }
                    }

                    // Contextual top bar actions
                    if (previewKind == "markdown" && preview.textContent.isNotEmpty()) {
                        IconButton(
                            onClick = { markdownRawMode = !markdownRawMode },
                            modifier = Modifier.size(38.dp)
                        ) {
                            Icon(
                                imageVector = if (markdownRawMode) Icons.AutoMirrored.Filled.Article else Icons.Default.Code,
                                contentDescription = if (markdownRawMode) "渲染视图" else "源码视图",
                                tint = if (markdownRawMode) VisorColors.Primary else VisorColors.TextSecondary,
                                modifier = Modifier.size(20.dp)
                            )
                        }
                    }
                    if ((previewKind == "code" || previewKind == "text" || (previewKind == "markdown" && markdownRawMode)) &&
                        preview.textContent.isNotEmpty()
                    ) {
                        IconButton(
                            onClick = { codeWrapLines = !codeWrapLines },
                            modifier = Modifier.size(38.dp)
                        ) {
                            Icon(
                                imageVector = Icons.AutoMirrored.Filled.WrapText,
                                contentDescription = "切换自动换行",
                                tint = if (codeWrapLines) VisorColors.Primary else VisorColors.TextSecondary,
                                modifier = Modifier.size(20.dp)
                            )
                        }
                    }
                    if (previewKind in setOf("markdown", "code", "text") && preview.textContent.isNotEmpty()) {
                        IconButton(
                            onClick = {
                                copyTextToClipboard(context, preview.textContent, if (preview.textHasMore) "已复制已加载部分，仍有内容未加载" else "已复制全文内容")
                            },
                            modifier = Modifier.size(38.dp)
                        ) {
                            Icon(
                                imageVector = Icons.Default.ContentCopy,
                                contentDescription = "复制内容",
                                tint = VisorColors.TextSecondary,
                                modifier = Modifier.size(19.dp)
                            )
                        }
                    }
                    if (previewKind == "image" && !preview.loading && preview.error.isBlank()) {
                        IconButton(
                            onClick = { if (!preview.savingToGallery) onSaveImageToGallery(context) },
                            modifier = Modifier.size(38.dp)
                        ) {
                            if (preview.savingToGallery) {
                                CircularProgressIndicator(
                                    modifier = Modifier.size(16.dp),
                                    strokeWidth = 2.dp,
                                    color = VisorColors.Primary
                                )
                            } else {
                                Icon(
                                    imageVector = Icons.Default.Download,
                                    contentDescription = "保存到相册",
                                    tint = VisorColors.TextSecondary,
                                    modifier = Modifier.size(20.dp)
                                )
                            }
                        }
                    }
                    IconButton(
                        onClick = { onOpenExternally(context) },
                        modifier = Modifier.size(38.dp)
                    ) {
                        Icon(
                            imageVector = Icons.AutoMirrored.Filled.OpenInNew,
                            contentDescription = "用其他应用打开",
                            tint = VisorColors.TextSecondary,
                            modifier = Modifier.size(19.dp)
                        )
                    }
                }
                HorizontalDivider(color = VisorColors.CardBorder, thickness = 0.6.dp)
            }

            // Notice banners for invalid UTF-8 replacement
            if (preview.invalidUtf8Replaced && preview.error.isBlank() && !preview.loading) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .background(VisorColors.AmberSoft)
                        .padding(horizontal = 14.dp, vertical = 7.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                ) {
                    Icon(
                        imageVector = Icons.Default.WarningAmber,
                        contentDescription = null,
                        tint = VisorColors.Amber,
                        modifier = Modifier.size(15.dp)
                    )
                    Text(
                        text = "文件包含非 UTF-8 字节序列，已按替代字符安全解码展示。",
                        fontSize = 11.5.sp,
                        color = VisorColors.Amber
                    )
                }
            }

            // Body Content
            Box(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth()
            ) {
                when {
                    preview.loading -> {
                        AttachmentLoadingState(
                            fileName = displayName,
                            progress = preview.downloadProgress
                        )
                    }

                    preview.error.isNotBlank() -> {
                        AttachmentErrorState(
                            message = preview.error,
                            onRetry = onRetry,
                            onOpenExternally = { onOpenExternally(context) }
                        )
                    }

                    meta?.tooLarge == true -> {
                        AttachmentTooLargeState(
                            name = displayName,
                            mimeType = displayMime,
                            sizeBytes = displaySize,
                            maxBytes = meta.maxBinaryBytes,
                            onOpenExternally = { onOpenExternally(context) }
                        )
                    }

                    previewKind == "markdown" && !markdownRawMode -> {
                        LazyVisorMarkdown(
                            markdown = preview.textContent.ifEmpty { "（空白文档）" },
                            modifier = Modifier.fillMaxSize(),
                            contentPadding = PaddingValues(horizontal = 18.dp, vertical = 16.dp),
                            density = MarkdownDensity.DEFAULT,
                            onFileLinkClick = onOpenNestedFileLink,
                            footerContent = if (preview.textHasMore || preview.textTruncated) {
                                {
                                    TextPaginationFooter(
                                        loadedBytes = preview.textNextOffset,
                                        totalBytes = displaySize,
                                        hasMore = preview.textHasMore,
                                        loadingMore = preview.loadingMore,
                                        onLoadMore = onLoadMoreText
                                    )
                                }
                            } else null
                        )
                    }

                    previewKind in setOf("code", "text", "markdown") -> {
                        CodeAndTextPreviewPane(
                            text = preview.textContent,
                            language = if (previewKind == "markdown") "markdown" else language,
                            wrapLines = codeWrapLines,
                            isDark = isDark,
                            loadedBytes = preview.textNextOffset,
                            totalBytes = displaySize,
                            hasMore = preview.textHasMore,
                            loadingMore = preview.loadingMore,
                            onLoadMore = onLoadMoreText
                        )
                    }

                    previewKind == "image" -> {
                        val imageModel: Any = remember(preview.localFilePath, preview.target.attachmentId, preview.target.url) {
                            val local = preview.localFilePath.takeIf { it.isNotBlank() }?.let(::File)
                            if (local != null && local.exists() && local.length() > 0L) {
                                local
                            } else {
                                resolveContentUrl(preview.target.attachmentId, preview.target.url)
                            }
                        }
                        ZoomableImagePreviewPane(
                            model = imageModel,
                            contentDescription = displayName,
                            savingToGallery = preview.savingToGallery,
                            onSaveToGallery = { onSaveImageToGallery(context) },
                            onOpenExternally = { onOpenExternally(context) }
                        )
                    }

                    previewKind == "pdf" -> {
                        val pdfFile = remember(preview.localFilePath) {
                            preview.localFilePath.takeIf { it.isNotBlank() }?.let(::File)
                        }
                        if (pdfFile != null && pdfFile.exists() && pdfFile.length() > 0L) {
                            PdfDocumentPreviewPane(
                                file = pdfFile,
                                onOpenExternally = { onOpenExternally(context) }
                            )
                        } else {
                            BinaryFilePreviewPane(
                                name = displayName,
                                mimeType = displayMime.ifBlank { "application/pdf" },
                                sizeBytes = displaySize,
                                previewKind = "pdf",
                                fromCache = preview.fromCache,
                                openingExternally = preview.downloadingExternal,
                                onOpenExternally = { onOpenExternally(context) }
                            )
                        }
                    }

                    else -> {
                        BinaryFilePreviewPane(
                            name = displayName,
                            mimeType = displayMime,
                            sizeBytes = displaySize,
                            previewKind = previewKind,
                            fromCache = preview.fromCache,
                            openingExternally = preview.downloadingExternal,
                            onOpenExternally = { onOpenExternally(context) }
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun CodeAndTextPreviewPane(
    text: String,
    language: String,
    wrapLines: Boolean,
    isDark: Boolean,
    loadedBytes: Long,
    totalBytes: Long,
    hasMore: Boolean,
    loadingMore: Boolean,
    onLoadMore: () -> Unit
) {
    val lines = remember(text) {
        if (text.isEmpty()) listOf("") else text.replace("\r\n", "\n").replace("\r", "\n").split("\n")
    }
    val lineNumDigits = remember(lines.size) { lines.size.toString().length.coerceAtLeast(3) }
    val gutterWidth = remember(lineNumDigits) { (lineNumDigits * 8 + 18).dp }
    val listState = rememberLazyListState()
    val horizontalScrollState = rememberScrollState()

    val shouldTriggerLoadMore by remember(lines.size, hasMore, loadingMore) {
        derivedStateOf {
            if (!hasMore || loadingMore) return@derivedStateOf false
            val lastVisible = listState.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0
            lastVisible >= (lines.size - 24).coerceAtLeast(0)
        }
    }
    LaunchedEffect(shouldTriggerLoadMore) {
        if (shouldTriggerLoadMore) {
            onLoadMore()
        }
    }

    val codeBg = if (isDark) Color(0xFF111319) else Color(0xFFFAF9F6)
    val gutterBg = if (isDark) Color(0xFF161922) else Color(0xFFF1EFE9)
    val gutterBorder = VisorColors.CardBorder

    SelectionContainer {
        LazyColumn(
            state = listState,
            modifier = Modifier
                .fillMaxSize()
                .background(codeBg)
                .then(if (!wrapLines) Modifier.horizontalScroll(horizontalScrollState) else Modifier),
            contentPadding = PaddingValues(vertical = 10.dp)
        ) {
            itemsIndexed(lines, key = { idx, _ -> idx }) { idx, rawLine ->
                val highlighted = remember(rawLine, language, isDark) {
                    CodeSyntaxHighlighter.highlightLine(rawLine, language, isDark)
                }
                Row(
                    modifier = Modifier
                        .then(if (wrapLines) Modifier.fillMaxWidth() else Modifier.widthIn(min = 380.dp))
                        .padding(end = 14.dp),
                    verticalAlignment = Alignment.Top
                ) {
                    Box(
                        modifier = Modifier
                            .width(gutterWidth)
                            .background(gutterBg)
                            .padding(end = 8.dp, top = 1.dp, bottom = 1.dp),
                        contentAlignment = Alignment.TopEnd
                    ) {
                        Text(
                            text = "${idx + 1}",
                            fontFamily = FontFamily.Monospace,
                            fontSize = 11.sp,
                            lineHeight = 18.sp,
                            color = VisorColors.TextMuted,
                            textAlign = TextAlign.End
                        )
                    }
                    Box(
                        modifier = Modifier
                            .width(1.dp)
                            .height(18.dp)
                            .background(gutterBorder)
                    )
                    Spacer(Modifier.width(10.dp))
                    Text(
                        text = highlighted,
                        fontFamily = FontFamily.Monospace,
                        fontSize = 12.sp,
                        lineHeight = 18.sp,
                        color = if (isDark) CodeSyntaxHighlighter.DarkPalette.plain else CodeSyntaxHighlighter.LightPalette.plain,
                        softWrap = wrapLines,
                        modifier = if (wrapLines) Modifier.weight(1f) else Modifier
                    )
                }
            }
            if (hasMore || totalBytes > loadedBytes) {
                item(key = "code_pagination_footer") {
                    Box(modifier = Modifier.padding(horizontal = 16.dp, vertical = 12.dp)) {
                        TextPaginationFooter(
                            loadedBytes = loadedBytes,
                            totalBytes = totalBytes,
                            hasMore = hasMore,
                            loadingMore = loadingMore,
                            onLoadMore = onLoadMore
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun TextPaginationFooter(
    loadedBytes: Long,
    totalBytes: Long,
    hasMore: Boolean,
    loadingMore: Boolean,
    onLoadMore: () -> Unit
) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(12.dp))
            .background(VisorColors.SurfaceMuted)
            .border(0.6.dp, VisorColors.CardBorder, RoundedCornerShape(12.dp))
            .padding(horizontal = 14.dp, vertical = 12.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(8.dp)
    ) {
        val loadedLabel = AttachmentUiHelper.formatSize(loadedBytes).ifBlank { "部分" }
        val totalLabel = AttachmentUiHelper.formatSize(totalBytes)
        Text(
            text = if (hasMore && totalLabel.isNotBlank()) {
                "已加载 $loadedLabel / 共 $totalLabel（长文本自动分段）"
            } else if (hasMore) {
                "内容较长，仍有更多未加载内容"
            } else {
                "已加载全部内容（$totalLabel）"
            },
            fontSize = 12.sp,
            color = VisorColors.TextSecondary,
            textAlign = TextAlign.Center
        )
        if (hasMore) {
            Button(
                onClick = onLoadMore,
                enabled = !loadingMore,
                shape = RoundedCornerShape(999.dp),
                colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Primary),
                contentPadding = PaddingValues(horizontal = 18.dp, vertical = 6.dp)
            ) {
                if (loadingMore) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(14.dp),
                        strokeWidth = 2.dp,
                        color = Color.White
                    )
                    Spacer(Modifier.width(8.dp))
                    Text("加载中…", fontSize = 12.5.sp)
                } else {
                    Text("继续加载更多", fontSize = 12.5.sp, fontWeight = FontWeight.SemiBold)
                }
            }
        }
    }
}

@Composable
private fun ZoomableImagePreviewPane(
    model: Any,
    contentDescription: String,
    savingToGallery: Boolean,
    onSaveToGallery: () -> Unit,
    onOpenExternally: () -> Unit
) {
    var scale by remember(model) { mutableFloatStateOf(1f) }
    var offset by remember(model) { mutableStateOf(Offset.Zero) }
    var containerSize by remember { mutableStateOf(IntSize.Zero) }

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(Color(0xFF0A0B0E))
            .onSizeChanged { containerSize = it }
            .pointerInput(model) {
                detectTapGestures(
                    onDoubleTap = {
                        if (scale > 1.05f) {
                            scale = 1f
                            offset = Offset.Zero
                        } else {
                            scale = 2.5f
                        }
                    }
                )
            }
            .pointerInput(model) {
                detectTransformGestures { _, pan, zoom, _ ->
                    val nextScale = (scale * zoom).coerceIn(1f, 5f)
                    if (nextScale <= 1.02f) {
                        scale = 1f
                        offset = Offset.Zero
                    } else {
                        val maxX = (containerSize.width * (nextScale - 1f)) / 2f
                        val maxY = (containerSize.height * (nextScale - 1f)) / 2f
                        scale = nextScale
                        offset = Offset(
                            x = (offset.x + pan.x).coerceIn(-maxX, maxX),
                            y = (offset.y + pan.y).coerceIn(-maxY, maxY)
                        )
                    }
                }
            },
        contentAlignment = Alignment.Center
    ) {
        AsyncImage(
            model = model,
            contentDescription = contentDescription,
            contentScale = ContentScale.Fit,
            modifier = Modifier
                .fillMaxSize()
                .graphicsLayer(
                    scaleX = scale,
                    scaleY = scale,
                    translationX = offset.x,
                    translationY = offset.y
                )
        )

        // Bottom floating controls: zoom reset + save to gallery + external app
        Row(
            modifier = Modifier
                .align(Alignment.BottomCenter)
                .padding(bottom = 18.dp, start = 16.dp, end = 16.dp)
                .clip(RoundedCornerShape(999.dp))
                .background(Color(0xCC141720))
                .border(0.7.dp, Color.White.copy(alpha = 0.16f), RoundedCornerShape(999.dp))
                .padding(horizontal = 12.dp, vertical = 7.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp)
        ) {
            if (scale > 1.05f) {
                Text(
                    text = "${(scale * 100).roundToInt()}% · 重置",
                    fontSize = 12.sp,
                    fontWeight = FontWeight.Medium,
                    color = Color(0xFFF26D3D),
                    modifier = Modifier.clickable {
                        scale = 1f
                        offset = Offset.Zero
                    }
                )
            } else {
                Text(
                    text = "双指缩放 / 双击放大",
                    fontSize = 11.5.sp,
                    color = Color.White.copy(alpha = 0.72f)
                )
            }
            Box(
                modifier = Modifier
                    .width(1.dp)
                    .height(14.dp)
                    .background(Color.White.copy(alpha = 0.2f))
            )
            Row(
                modifier = Modifier.clickable(enabled = !savingToGallery, onClick = onSaveToGallery),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp)
            ) {
                Icon(
                    imageVector = Icons.Default.Download,
                    contentDescription = "保存到相册",
                    tint = Color.White,
                    modifier = Modifier.size(15.dp)
                )
                Text(
                    text = if (savingToGallery) "保存中…" else "存到相册",
                    fontSize = 12.sp,
                    fontWeight = FontWeight.Medium,
                    color = Color.White
                )
            }
            Box(
                modifier = Modifier
                    .width(1.dp)
                    .height(14.dp)
                    .background(Color.White.copy(alpha = 0.2f))
            )
            Text(
                text = "外部打开",
                fontSize = 12.sp,
                fontWeight = FontWeight.Medium,
                color = Color.White.copy(alpha = 0.88f),
                modifier = Modifier.clickable(onClick = onOpenExternally)
            )
        }
    }
}

private class PdfSession(
    val pfd: ParcelFileDescriptor,
    val renderer: PdfRenderer,
    val mutex: Mutex = Mutex()
) {
    val pageCount: Int get() = renderer.pageCount

    fun closeQuietly() {
        runCatching { renderer.close() }
        runCatching { pfd.close() }
    }
}

@Composable
private fun PdfDocumentPreviewPane(
    file: File,
    onOpenExternally: () -> Unit
) {
    var session by remember(file.absolutePath) { mutableStateOf<PdfSession?>(null) }
    var openError by remember(file.absolutePath) { mutableStateOf("") }
    var zoomScale by remember(file.absolutePath) { mutableFloatStateOf(1f) }
    val listState = rememberLazyListState()
    val density = LocalDensity.current

    DisposableEffect(file.absolutePath) {
        var opened: PdfSession? = null
        runCatching {
            val pfd = ParcelFileDescriptor.open(file, ParcelFileDescriptor.MODE_READ_ONLY)
            val renderer = PdfRenderer(pfd)
            opened = PdfSession(pfd, renderer)
            session = opened
            openError = ""
        }.onFailure { e ->
            openError = e.message ?: "无法使用内置 PDF 引擎解析此文件（可能受密码保护或格式异常）"
        }
        onDispose {
            opened?.closeQuietly()
            session = null
        }
    }

    if (openError.isNotBlank()) {
        AttachmentErrorState(
            message = openError,
            onRetry = onOpenExternally,
            retryLabel = "用其他应用打开 PDF",
            onOpenExternally = onOpenExternally,
            showSecondaryExternal = false
        )
        return
    }

    val active = session
    if (active == null) {
        AttachmentLoadingState(fileName = file.name, progress = 0)
        return
    }

    val totalPages = active.pageCount
    if (totalPages <= 0) {
        AttachmentErrorState(
            message = "PDF 文档为空（0 页）",
            onRetry = onOpenExternally,
            retryLabel = "用其他应用打开",
            onOpenExternally = onOpenExternally,
            showSecondaryExternal = false
        )
        return
    }

    val currentPage by remember {
        derivedStateOf { (listState.firstVisibleItemIndex + 1).coerceIn(1, totalPages) }
    }
    val renderWidthPx = remember(density, zoomScale) {
        with(density) { (380.dp.toPx() * zoomScale * 1.6f).roundToInt().coerceIn(720, 2200) }
    }

    Box(modifier = Modifier.fillMaxSize()) {
        LazyColumn(
            state = listState,
            modifier = Modifier
                .fillMaxSize()
                .background(VisorColors.SurfaceMuted),
            contentPadding = PaddingValues(start = 12.dp, end = 12.dp, top = 12.dp, bottom = 72.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp)
        ) {
            items(totalPages, key = { pageIdx -> "pdf_page_${file.absolutePath}_$pageIdx" }) { pageIdx ->
                PdfPageCard(
                    session = active,
                    pageIndex = pageIdx,
                    targetWidthPx = renderWidthPx
                )
            }
        }

        // Bottom floating PDF toolbar: page indicator + zoom +/- + open externally
        Row(
            modifier = Modifier
                .align(Alignment.BottomCenter)
                .padding(bottom = 14.dp)
                .shadow(6.dp, RoundedCornerShape(999.dp))
                .clip(RoundedCornerShape(999.dp))
                .background(VisorColors.CardBg)
                .border(0.7.dp, VisorColors.CardBorder, RoundedCornerShape(999.dp))
                .padding(horizontal = 12.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp)
        ) {
            Text(
                text = "第 $currentPage / $totalPages 页",
                fontSize = 12.sp,
                fontWeight = FontWeight.SemiBold,
                color = VisorColors.TextPrimary
            )
            Box(
                modifier = Modifier
                    .size(26.dp)
                    .clip(CircleShape)
                    .background(VisorColors.SurfaceMuted)
                    .clickable { zoomScale = (zoomScale - 0.25f).coerceAtLeast(0.75f) },
                contentAlignment = Alignment.Center
            ) {
                Icon(Icons.Default.Remove, contentDescription = "缩小", tint = VisorColors.TextPrimary, modifier = Modifier.size(15.dp))
            }
            Text(
                text = "${(zoomScale * 100).roundToInt()}%",
                fontSize = 11.5.sp,
                color = VisorColors.TextSecondary
            )
            Box(
                modifier = Modifier
                    .size(26.dp)
                    .clip(CircleShape)
                    .background(VisorColors.SurfaceMuted)
                    .clickable { zoomScale = (zoomScale + 0.25f).coerceAtMost(2.0f) },
                contentAlignment = Alignment.Center
            ) {
                Icon(Icons.Default.Add, contentDescription = "放大", tint = VisorColors.TextPrimary, modifier = Modifier.size(15.dp))
            }
            Text(
                text = "外部打开",
                fontSize = 12.sp,
                fontWeight = FontWeight.SemiBold,
                color = VisorColors.Primary,
                modifier = Modifier.clickable(onClick = onOpenExternally)
            )
        }
    }
}

@Composable
private fun PdfPageCard(
    session: PdfSession,
    pageIndex: Int,
    targetWidthPx: Int
) {
    var pageBitmap by remember(session, pageIndex, targetWidthPx) { mutableStateOf<Bitmap?>(null) }
    var aspectRatio by remember(session, pageIndex) { mutableFloatStateOf(0.707f) } // A4 default

    LaunchedEffect(session, pageIndex, targetWidthPx) {
        val rendered = withContext(Dispatchers.IO) {
            runCatching {
                session.mutex.withLock {
                    session.renderer.openPage(pageIndex).use { page ->
                        val pw = page.width.coerceAtLeast(1)
                        val ph = page.height.coerceAtLeast(1)
                        val ratio = pw.toFloat() / ph.toFloat()
                        val outW = targetWidthPx
                        val outH = (outW / ratio).roundToInt().coerceIn(200, 3600)
                        val bmp = Bitmap.createBitmap(outW, outH, Bitmap.Config.ARGB_8888)
                        Canvas(bmp).drawColor(AndroidColor.WHITE)
                        page.render(bmp, null, null, PdfRenderer.Page.RENDER_MODE_FOR_DISPLAY)
                        bmp to ratio
                    }
                }
            }.getOrNull()
        }
        if (rendered != null) {
            aspectRatio = rendered.second
            pageBitmap = rendered.first
        }
    }

    Box(
        modifier = Modifier
            .fillMaxWidth()
            .aspectRatio(aspectRatio)
            .shadow(2.dp, RoundedCornerShape(10.dp))
            .clip(RoundedCornerShape(10.dp))
            .background(Color.White),
        contentAlignment = Alignment.Center
    ) {
        val bmp = pageBitmap
        if (bmp != null) {
            Image(
                bitmap = bmp.asImageBitmap(),
                contentDescription = "PDF 第 ${pageIndex + 1} 页",
                contentScale = ContentScale.Fit,
                modifier = Modifier.fillMaxSize()
            )
        } else {
            CircularProgressIndicator(
                modifier = Modifier.size(22.dp),
                strokeWidth = 2.dp,
                color = VisorColors.Primary
            )
        }
        Box(
            modifier = Modifier
                .align(Alignment.BottomEnd)
                .padding(8.dp)
                .clip(RoundedCornerShape(6.dp))
                .background(Color.Black.copy(alpha = 0.45f))
                .padding(horizontal = 6.dp, vertical = 2.dp)
        ) {
            Text("${pageIndex + 1}", fontSize = 10.sp, color = Color.White)
        }
    }
}

@Composable
private fun BinaryFilePreviewPane(
    name: String,
    mimeType: String,
    sizeBytes: Long,
    previewKind: String,
    fromCache: Boolean,
    openingExternally: Boolean,
    onOpenExternally: () -> Unit
) {
    val accent = AttachmentUiHelper.accentFor(previewKind)
    Box(
        modifier = Modifier
            .fillMaxSize()
            .padding(24.dp),
        contentAlignment = Alignment.Center
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .clip(RoundedCornerShape(20.dp))
                .background(VisorColors.CardBg)
                .border(0.7.dp, VisorColors.CardBorder, RoundedCornerShape(20.dp))
                .padding(horizontal = 24.dp, vertical = 28.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(12.dp)
        ) {
            Box(
                modifier = Modifier
                    .size(64.dp)
                    .clip(RoundedCornerShape(18.dp))
                    .background(accent.copy(alpha = 0.12f)),
                contentAlignment = Alignment.Center
            ) {
                Icon(
                    imageVector = AttachmentUiHelper.iconFor(previewKind),
                    contentDescription = null,
                    tint = accent,
                    modifier = Modifier.size(32.dp)
                )
            }
            Text(
                text = name,
                fontSize = 16.sp,
                fontWeight = FontWeight.Bold,
                color = VisorColors.TextPrimary,
                textAlign = TextAlign.Center,
                maxLines = 3,
                overflow = TextOverflow.Ellipsis
            )
            val detailRows = buildList {
                if (mimeType.isNotBlank()) add("类型：${mimeType.substringBefore(';')}")
                val sz = AttachmentUiHelper.formatSize(sizeBytes)
                if (sz.isNotBlank()) add("大小：$sz")
                if (fromCache) add("状态：已离线缓存到本地")
            }
            if (detailRows.isNotEmpty()) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(12.dp))
                        .background(VisorColors.SurfaceMuted)
                        .padding(horizontal = 14.dp, vertical = 10.dp),
                    verticalArrangement = Arrangement.spacedBy(4.dp)
                ) {
                    detailRows.forEach { line ->
                        Text(line, fontSize = 12.5.sp, color = VisorColors.TextSecondary)
                    }
                }
            }
            Text(
                text = "该格式暂不支持应用内直接排版预览，可通过系统其他应用打开查看。",
                fontSize = 12.5.sp,
                color = VisorColors.TextMuted,
                textAlign = TextAlign.Center
            )
            Spacer(Modifier.height(4.dp))
            Button(
                onClick = onOpenExternally,
                enabled = !openingExternally,
                modifier = Modifier
                    .fillMaxWidth()
                    .height(44.dp),
                shape = RoundedCornerShape(999.dp),
                colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Primary)
            ) {
                if (openingExternally) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(16.dp),
                        strokeWidth = 2.dp,
                        color = Color.White
                    )
                    Spacer(Modifier.width(8.dp))
                    Text("正在准备文件…", fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
                } else {
                    Icon(Icons.AutoMirrored.Filled.OpenInNew, contentDescription = null, modifier = Modifier.size(17.dp))
                    Spacer(Modifier.width(6.dp))
                    Text("用其他应用打开", fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
                }
            }
        }
    }
}

@Composable
private fun AttachmentLoadingState(fileName: String, progress: Int) {
    Box(
        modifier = Modifier
            .fillMaxSize()
            .padding(24.dp),
        contentAlignment = Alignment.Center
    ) {
        Column(
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(12.dp),
            modifier = Modifier.widthIn(max = 260.dp)
        ) {
            CircularProgressIndicator(
                modifier = Modifier.size(28.dp),
                strokeWidth = 2.6.dp,
                color = VisorColors.Primary
            )
            Text(
                text = "正在加载「$fileName」…",
                fontSize = 13.5.sp,
                color = VisorColors.TextSecondary,
                textAlign = TextAlign.Center,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis
            )
            if (progress in 1..99) {
                LinearProgressIndicator(
                    progress = { progress / 100f },
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(5.dp)
                        .clip(RoundedCornerShape(999.dp)),
                    color = VisorColors.Primary,
                    trackColor = VisorColors.PrimarySoft
                )
                Text("$progress%", fontSize = 11.5.sp, color = VisorColors.TextMuted)
            }
        }
    }
}

@Composable
private fun AttachmentErrorState(
    message: String,
    onRetry: () -> Unit,
    retryLabel: String = "重新加载",
    onOpenExternally: () -> Unit,
    showSecondaryExternal: Boolean = true
) {
    Box(
        modifier = Modifier
            .fillMaxSize()
            .padding(24.dp),
        contentAlignment = Alignment.Center
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .clip(RoundedCornerShape(18.dp))
                .background(VisorColors.CardBg)
                .border(0.7.dp, VisorColors.CardBorder, RoundedCornerShape(18.dp))
                .padding(22.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(12.dp)
        ) {
            Icon(
                imageVector = Icons.Default.ErrorOutline,
                contentDescription = null,
                tint = VisorColors.Coral,
                modifier = Modifier.size(34.dp)
            )
            Text(
                text = "无法预览附件",
                fontSize = 16.sp,
                fontWeight = FontWeight.Bold,
                color = VisorColors.TextPrimary
            )
            Text(
                text = message,
                fontSize = 13.sp,
                lineHeight = 19.sp,
                color = VisorColors.TextSecondary,
                textAlign = TextAlign.Center
            )
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp)
            ) {
                Button(
                    onClick = onRetry,
                    modifier = Modifier.weight(1f),
                    shape = RoundedCornerShape(999.dp),
                    colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Primary)
                ) {
                    Icon(Icons.Default.Refresh, contentDescription = null, modifier = Modifier.size(16.dp))
                    Spacer(Modifier.width(5.dp))
                    Text(retryLabel, fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
                }
                if (showSecondaryExternal) {
                    OutlinedButton(
                        onClick = onOpenExternally,
                        modifier = Modifier.weight(1f),
                        shape = RoundedCornerShape(999.dp)
                    ) {
                        Text("外部打开", fontSize = 13.sp, color = VisorColors.TextPrimary)
                    }
                }
            }
        }
    }
}

@Composable
private fun AttachmentTooLargeState(
    name: String,
    mimeType: String,
    sizeBytes: Long,
    maxBytes: Long,
    onOpenExternally: () -> Unit
) {
    Box(
        modifier = Modifier
            .fillMaxSize()
            .padding(24.dp),
        contentAlignment = Alignment.Center
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .clip(RoundedCornerShape(18.dp))
                .background(VisorColors.CardBg)
                .border(0.7.dp, VisorColors.CardBorder, RoundedCornerShape(18.dp))
                .padding(22.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(12.dp)
        ) {
            Icon(
                imageVector = Icons.Default.WarningAmber,
                contentDescription = null,
                tint = VisorColors.Amber,
                modifier = Modifier.size(36.dp)
            )
            Text(
                text = "文件过大，暂不直接内联加载",
                fontSize = 16.sp,
                fontWeight = FontWeight.Bold,
                color = VisorColors.TextPrimary
            )
            Text(
                text = "「$name」体积为 ${AttachmentUiHelper.formatSize(sizeBytes)}，超过手机端内联预览阈值（${AttachmentUiHelper.formatSize(maxBytes)}）。",
                fontSize = 13.sp,
                lineHeight = 19.sp,
                color = VisorColors.TextSecondary,
                textAlign = TextAlign.Center
            )
            if (mimeType.isNotBlank()) {
                Text(
                    text = "MIME：$mimeType",
                    fontSize = 11.5.sp,
                    color = VisorColors.TextMuted
                )
            }
            Button(
                onClick = onOpenExternally,
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(999.dp),
                colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Primary)
            ) {
                Icon(Icons.AutoMirrored.Filled.OpenInNew, contentDescription = null, modifier = Modifier.size(16.dp))
                Spacer(Modifier.width(6.dp))
                Text("尝试用其他应用打开", fontSize = 13.5.sp, fontWeight = FontWeight.SemiBold)
            }
        }
    }
}

private fun copyTextToClipboard(context: Context, text: String, toastMsg: String) {
    runCatching {
        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager
        cm?.setPrimaryClip(ClipData.newPlainText("visor_attachment", text))
        Toast.makeText(context, toastMsg, Toast.LENGTH_SHORT).show()
    }
}
