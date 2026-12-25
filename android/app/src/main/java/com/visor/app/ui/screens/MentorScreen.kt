package com.visor.app.ui.screens

import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.School
import androidx.compose.runtime.Composable
import com.visor.app.ui.CompanionPaneState
import com.visor.app.ui.components.CompanionWorkspace
import com.visor.app.ui.components.CompanionWorkspaceSpec
import com.visor.app.ui.theme.VisorColors

@Composable
fun MentorScreen(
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
    onCreateGoal: (title: String, description: String, category: String, progress: Int, onDone: () -> Unit) -> Unit,
    onUpdateGoal: (goalId: String, title: String?, description: String?, category: String?, progress: Int?, status: String?, onDone: () -> Unit) -> Unit,
    onDeleteGoal: (goalId: String) -> Unit
) {
    val spec = CompanionWorkspaceSpec(
        title = "导师",
        subtitle = "基于你的真实任务记录与学习进度，陪你做架构推演与深度复盘",
        icon = Icons.Filled.School,
        accentColor = VisorColors.Emerald,
        accentSoftColor = VisorColors.EmeraldSoft,
        emptyTitle = "想一起把哪个问题想透？",
        emptyDescription = "我是你的真实成长导师，会实时读取你在 Visor 中的任务记录、待办、项目进展与学习目标，通过关键提问、框架拆解与反例校验帮你沉淀判断力。",
        guideSectionTitle = "基于你当前状态的思考切入点",
        inputPlaceholder = "抛出你正在权衡的难题或复盘主题…",
        thinkingHint = "导师正在结合你的真实数据思考…",
        loadingHint = "正在从服务端读取真实任务与成长进度…"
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
        onCreateGoal = onCreateGoal,
        onUpdateGoal = onUpdateGoal,
        onDeleteGoal = onDeleteGoal
    )
}
