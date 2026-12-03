-keep class dev.gazedrop.xr.model.** { *; }
-keep class com.pico.spatial.** { *; }
-dontwarn com.pico.spatial.**
-keepattributes *Annotation*, InnerClasses
-dontnote kotlinx.serialization.AnnotationsKt
-keepclassmembers class kotlinx.serialization.json.** {
    *** Companion;
}
-keepclasseswithmembers class kotlinx.serialization.json.** {
    kotlinx.serialization.KSerializer serializer(...);
}
-keep,includedescriptorclasses class dev.gazedrop.xr.**$$serializer { *; }
-keepclassmembers class dev.gazedrop.xr.** {
    *** Companion;
}
-keepclasseswithmembers class dev.gazedrop.xr.** {
    kotlinx.serialization.KSerializer serializer(...);
}
