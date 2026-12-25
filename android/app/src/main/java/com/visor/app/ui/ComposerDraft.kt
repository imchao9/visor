package com.visor.app.ui

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.visor.app.data.LocalProjectDto
import com.visor.app.data.ControllerCommandRequest
import com.visor.app.ui.components.PendingImageAttachment
import kotlinx.coroutines.Job

/** Owned by the activity ViewModel. No screenshots or unsent text are written to disk. */
class ComposerDrafts {
    val main = ComposerDraft()
    val quick = ComposerDraft()
    var quickProject by mutableStateOf<LocalProjectDto?>(null)
    private val projects = mutableMapOf<Pair<String, Boolean>, ComposerDraft>()
    private val remotes = mutableMapOf<Pair<String, Int>, ComposerDraft>()

    fun project(key: String, todo: Boolean) = projects.getOrPut(key to todo) { ComposerDraft() }
    fun remote(node: String, display: Int) = remotes.getOrPut(node to display) { ComposerDraft() }
}

enum class ComposerRoute { ASK, TODO, COMMAND, UNSUPPORTED_ATTACHMENT }

fun composerRoute(mode: String, hasImages: Boolean): ComposerRoute = when {
    mode != "agent" && hasImages -> ComposerRoute.UNSUPPORTED_ATTACHMENT
    mode == "ask" -> ComposerRoute.ASK
    mode == "todo" -> ComposerRoute.TODO
    else -> ComposerRoute.COMMAND
}

/** Only task creation needs a task ID. Other actions can succeed with a reply alone. */
internal fun commandAccepted(direct: Boolean, action: String, taskId: String?): Boolean =
    !taskId.isNullOrBlank() || (!direct && action.isNotBlank() &&
        action != "dispatch_task" && action != "create_todo")

class ComposerDraft(private val nanoTime: () -> Long = System::nanoTime) {
    // The mic takes the send button's place. A fast receipt must not turn a double tap into a recording.
    private var clearedAt: Long? = null
    fun canStartVoice(): Boolean = !sending && (clearedAt?.let { nanoTime() - it >= 450_000_000L } ?: true)

    private var content by mutableStateOf("")
    private var revision = 0L
    private var voiceRevision = 0L
    private var pending: Any? = null
    private var optimizeJob: Job? = null
    var optimizing by mutableStateOf(false)
        private set
    var sending by mutableStateOf(false)
        private set
    internal var failedDispatch by mutableStateOf<Pair<ControllerCommandRequest, DispatchIssue>?>(null)
    var mode by mutableStateOf("agent")
    var tool by mutableStateOf("auto")
    var executor by mutableStateOf("auto")
    var confirm by mutableStateOf(false)
    var original by mutableStateOf<String?>(null)
    var reason by mutableStateOf("")
    var stagedNonce: Long? = null
    val images = mutableStateListOf<PendingImageAttachment>()
    var text: String
        get() = content
        set(value) {
            failedDispatch = null
            revision++
            invalidate()
            content = value
            if (value.isEmpty()) clearPreview()
        }

    // Only the user can confirm an unacknowledged task was found in the list.
    internal fun acknowledgeDispatch(request: ControllerCommandRequest): Boolean {
        if (sending || failedDispatch != (request to DispatchIssue.UNKNOWN)) return false
        text = ""
        images.removeAll { it.attachmentId in request.attachmentIds }
        clearedAt = nanoTime()
        return true
    }

    fun clearPreview() {
        original = null
        reason = ""
    }

    fun invalidateVoice() { voiceRevision++ }

    fun invalidate() {
        invalidateVoice()
        pending = null
        optimizing = false
        optimizeJob?.cancel()
        optimizeJob = null
    }

    fun voiceResult(): (String) -> Unit {
        val initial = voiceRevision
        return { words ->
            if (initial == voiceRevision && !sending && words.isNotBlank()) {
                text = if (text.isBlank()) words.trim() else text + " " + words.trim()
            }
        }
    }

    fun optimize(
        request: (String, (String, String) -> Unit, (String) -> Unit) -> Job,
        onError: (String) -> Unit
    ) {
        if (optimizing) return invalidate()
        if (sending || mode != "agent" || text.isBlank()) return
        val before = text
        val ticket = Any()
        pending = ticket
        optimizing = true
        fun finish(): Boolean {
            if (ticket !== pending) return false
            pending = null
            optimizeJob = null
            optimizing = false
            return true
        }
        val job = request(before.trim(), { result, why ->
            if (finish()) {
                if (result.isBlank()) onError("优化结果为空，已保留原文")
                else {
                    original = original ?: before
                    reason = why
                    text = result
                }
            }
        }, { if (finish()) onError(it) })
        if (pending === ticket) optimizeJob = job
    }

    /** Complete only the submitted revision. Later edits, including retyping the same text, win. */
    fun submit(send: (complete: (Boolean) -> Unit) -> Unit) {
        if (sending || (text.isBlank() && images.isEmpty())) return
        invalidate()
        val sentRevision = revision
        val sentImages = images.map { it.localId }.toSet()
        sending = true
        var finished = false
        send { success ->
            if (!finished) {
                finished = true
                sending = false
                if (success) {
                    if (revision == sentRevision) text = ""
                    clearPreview()
                    images.removeAll { it.localId in sentImages }
                    if (text.isBlank() && images.isEmpty()) clearedAt = nanoTime()
                }
            }
        }
    }
}
