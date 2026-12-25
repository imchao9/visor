package com.visor.app.ui.screens

import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.AutoAwesome
import androidx.compose.runtime.Composable
import com.visor.app.ui.CompanionPaneState
import com.visor.app.ui.components.CompanionWorkspace
import com.visor.app.ui.components.CompanionWorkspaceSpec
import com.visor.app.ui.theme.VisorColors

@Composable
fun AssistantScreen(
    paneState: CompanionPaneState,
    onSelectSession: (String) -> Unit,
    onStartNewSession: () -> Unit,
    onSendMessage: (String) -> Unit,
    onRetrySend: () -> Unit,
    onDismissSendError: () -> Unit,
    onDeleteSession: (String) -> Unit,
    onRetryLoad: () -> Unit,
    onClearError: () -> Unit,
    onOpenModelSettings: () -> Unit,
    onOpenDispatch: () -> Unit = {}
) {
    val spec = CompanionWorkspaceSpec(
        title = "助理",
        subtitle = "基于你的真实待办与任务流，聚焦日常推进、纪要整理与简报起草",
        icon = Icons.Filled.AutoAwesome,
        accentColor = VisorColors.Primary,
        accentSoftColor = VisorColors.PrimarySoft,
        emptyTitle = "今天需要我帮你推进什么？",
        emptyDescription = "我是你的执行助理，会结合你当前的真实待办、待审批操作与任务进度，帮你拆解优先级、起草同步简报，或改写高质量 Agent 任务指令。",
        guideSectionTitle = "高频场景 · 点一下直接开始",
        inputPlaceholder = "告诉助理你想完成的事情…",
        thinkingHint = "助理正在结合你的任务数据整理方案…",
        loadingHint = "正在从服务端读取实时待办与任务状态…"
    )

    CompanionWorkspace(
        paneState = paneState,
        spec = spec,
        onSelectSession = onSelectSession,
        onStartNewSession = onStartNewSession,
        onSendMessage = onSendMessage,
        onRetrySend = onRetrySend,
        onDismissSendError = onDismissSendError,
        onDeleteSession = onDeleteSession,
        onRetryLoad = onRetryLoad,
        onClearError = onClearError,
        onOpenModelSettings = onOpenModelSettings,
        onOpenDispatch = onOpenDispatch
    )
}
