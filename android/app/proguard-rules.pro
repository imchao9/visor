# Preserve generic signatures and annotations for Gson & Compose
-keepattributes Signature, *Annotation*, InnerClasses, EnclosingMethod

# Keep all Gson DTO models and their fields
-keep class com.visor.app.data.** { *; }

# Gson TypeToken / reflection safety
-keep class com.google.gson.reflect.TypeToken { *; }
-keep class * extends com.google.gson.reflect.TypeToken

# Suppress harmless optional platform warnings from OkHttp / Okio / Conscrypt
-dontwarn okhttp3.**
-dontwarn okio.**
-dontwarn org.conscrypt.**
-dontwarn org.bouncycastle.**
-dontwarn org.openjsse.**
