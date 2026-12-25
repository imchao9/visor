package com.visor.app.v2.engine

import android.app.*
import android.content.Context
import android.content.Intent
import android.net.Uri
import com.visor.app.MainActivity
import com.visor.app.R

internal fun showHandoffNotice(context: Context, url: String?) {
    val manager = context.getSystemService(NotificationManager::class.java)
    val channel = "handoff"
    val intent = if (url == null) Intent(context, MainActivity::class.java).setAction("visor.TRANSFERS")
        else Intent(Intent.ACTION_VIEW, Uri.parse(url))
    val pending = PendingIntent.getActivity(context, 0, intent, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    runCatching {
        manager.createNotificationChannel(NotificationChannel(channel, "Mac 接力", NotificationManager.IMPORTANCE_DEFAULT))
        manager.notify(if (url == null) 21 else 22, Notification.Builder(context, channel)
            .setSmallIcon(R.mipmap.ic_launcher)
            .setContentTitle(if (url == null) "Mac 发来文件 · 查看" else "Mac 发来网页 · 直接打开")
            .setContentIntent(pending).setAutoCancel(true).build())
    }
}
