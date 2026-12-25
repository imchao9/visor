package com.visor.app.ui

import android.Manifest
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import com.visor.app.MainActivity
import com.visor.app.R

object TaskNotificationHelper {
    private const val CHANNEL_ID = "visor_tasks_alerts"
    private const val CHANNEL_NAME = "任务完成与高危审批"

    fun ensureChannel(context: Context) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val mgr = context.getSystemService(Context.NOTIFICATION_SERVICE) as? NotificationManager ?: return
            if (mgr.getNotificationChannel(CHANNEL_ID) == null) {
                val ch = NotificationChannel(CHANNEL_ID, CHANNEL_NAME, NotificationManager.IMPORTANCE_HIGH).apply {
                    description = "电脑任务执行完成、失败或请求高危审批时及时提醒"
                    enableVibration(true)
                }
                mgr.createNotificationChannel(ch)
            }
        }
    }

    private const val SHOW_TASK = "com.visor.app.SHOW_TASK"

    fun destination(intent: Intent): TaskNotice? {
        if (intent.action != SHOW_TASK) return null
        fun id(name: String) = intent.getStringExtra(name)?.takeIf { it.isNotBlank() }
        return TaskNotice(
            id("task") ?: return null, id("sub") ?: return null, id("node") ?: return null,
            intent.getStringExtra("run") ?: return null, "", ""
        )
    }

    fun notifyTaskEvent(context: Context, key: String, title: String, body: String, notice: TaskNotice? = null) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            val granted = ContextCompat.checkSelfPermission(
                context,
                Manifest.permission.POST_NOTIFICATIONS
            ) == PackageManager.PERMISSION_GRANTED
            if (!granted) return
        }
        ensureChannel(context)

        val openIntent = Intent(context, MainActivity::class.java).apply {
            if (notice != null) {
                action = SHOW_TASK
                putExtra("task", notice.taskId)
                putExtra("sub", notice.subId)
                putExtra("node", notice.nodeId)
                putExtra("run", notice.runId)
            }
            flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
        }
        val piFlags = PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        val pendingIntent = PendingIntent.getActivity(context, key.hashCode(), openIntent, piFlags)

        val notification = NotificationCompat.Builder(context, CHANNEL_ID)
            .setSmallIcon(R.mipmap.ic_launcher)
            .setContentTitle(title)
            .setContentText(body)
            .setStyle(NotificationCompat.BigTextStyle().bigText(body))
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setAutoCancel(true)
            .setContentIntent(pendingIntent)
            .build()

        runCatching {
            NotificationManagerCompat.from(context).notify(key.hashCode(), notification)
        }
    }
}
