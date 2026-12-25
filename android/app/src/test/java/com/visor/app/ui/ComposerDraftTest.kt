package com.visor.app.ui

import com.visor.app.ui.components.PendingImageAttachment
import kotlinx.coroutines.Job
import org.junit.Assert.*
import org.junit.Test

class ComposerDraftTest {
    @Test fun fastSendDoesNotStartRecordingOnSecondTap() {
        var now = 0L
        val draft = ComposerDraft { now }
        assertTrue(draft.canStartVoice())
        draft.text = "检查"
        draft.submit { it(true) }
        now += 250_000_000L
        assertFalse(draft.canStartVoice())
        now += 200_000_000L
        assertTrue(draft.canStartVoice())
    }

    @Test fun directTaskAndTodoNeedAReceiptButStatusReplyDoesNot() {
        assertFalse(commandAccepted(true, "chat_reply", null))
        assertFalse(commandAccepted(false, "dispatch_task", " "))
        assertFalse(commandAccepted(false, "create_todo", null))
        assertFalse(commandAccepted(false, "", null))
        assertTrue(commandAccepted(false, "list_todos", null))
        assertTrue(commandAccepted(true, "dispatch_task", "task-id"))
    }

    @Test fun askAndTodoNeverDispatchImages() {
        assertEquals(ComposerRoute.ASK, composerRoute("ask", false))
        assertEquals(ComposerRoute.TODO, composerRoute("todo", false))
        for (mode in listOf("ask", "todo")) {
            assertEquals(ComposerRoute.UNSUPPORTED_ATTACHMENT, composerRoute(mode, true))
        }
        assertEquals(ComposerRoute.COMMAND, composerRoute("agent", true))
    }

    @Test fun projectsModesAndDisplaysAreIndependent() {
        val store = ComposerDrafts()
        store.project("a", false).text = "甲的任务"
        store.remote("a", 1).text = "屏幕一"
        assertEquals("", store.project("a", true).text)
        assertEquals("", store.project("b", false).text)
        assertEquals("", store.remote("b", 1).text)
        assertEquals("", store.remote("a", 2).text)
        assertEquals("甲的任务", store.project("a", false).text)
        assertEquals("屏幕一", store.remote("a", 1).text)
    }

    @Test fun cancelThenRetryIgnoresLateSuccessAndError() {
        val draft = ComposerDraft().apply { text = "  复查报告  " }
        val job = Job()
        lateinit var late: (String,String) -> Unit
        lateinit var failure: (String) -> Unit
        draft.optimize({ _, ok, error -> late = ok; failure = error; job }) { fail(it) }
        draft.optimize({ _, _, _ -> error("duplicate request") }) { fail(it) }
        assertTrue(job.isCancelled)
        lateinit var current: (String,String) -> Unit
        draft.optimize({ _, ok, _ -> current = ok; Job() }) { fail(it) }
        late("旧回答", "")
        failure("旧错误")
        assertTrue(draft.optimizing)
        current("新回答", "理由")
        assertEquals("新回答", draft.text)
        assertEquals("  复查报告  ", draft.original)
        assertFalse(draft.optimizing)
    }

    @Test fun typingInvalidatesBothOptimizationAndDictation() {
        val draft = ComposerDraft().apply { text = "初稿" }
        lateinit var callback: (String,String) -> Unit
        draft.optimize({ _, ok, _ -> callback = ok; Job() }) { fail(it) }
        val voice = draft.voiceResult()
        draft.text = "更新的条件"
        callback("旧优化", "")
        voice("旧语音")
        assertEquals("更新的条件", draft.text)
        draft.voiceResult()("新听写")
        assertEquals("更新的条件 新听写", draft.text)
        assertFalse(draft.sending)
    }

    @Test fun retypedSameWordsAndNewImagesSurviveReceipt() {
        val draft = ComposerDraft().apply { text = "同一条" }
        fun image(id: String) = PendingImageAttachment(id, "pic", "image/png", byteArrayOf(), null, "ready", "shared")
        draft.images.add(image("old"))
        lateinit var reply: (Boolean) -> Unit
        draft.submit { reply = it }
        draft.submit { fail("duplicate send") }
        draft.text = ""
        draft.text = "同一条"
        draft.images.add(image("new"))
        reply(true)
        assertEquals("同一条", draft.text)
        assertEquals(listOf("new"), draft.images.map { it.localId })
        assertFalse(draft.sending)
    }

    @Test fun failedRequestRetainsPreviewAndRetryClearsSubmittedDraftEvenWhenAway() {
        val draft = ComposerDraft().apply { text = "优化后"; original = "原文" }
        draft.submit { it(false) }
        assertEquals("原文", draft.original)
        assertEquals("优化后", draft.text)
        draft.submit { draft.invalidate(); it(true) }
        assertEquals("", draft.text)
        assertNull(draft.original)
    }
}
