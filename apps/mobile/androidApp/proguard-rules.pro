# Keep gomobile JNI and generated Go/Java binding classes
-keep class go.** { *; }
-keep class io.github.xinghe98.skein.core.mobile.** { *; }
-dontwarn go.**

# Keep kotlinx.serialization serializers
-keepattributes *Annotation*, InnerClasses
-dontnote kotlinx.serialization.AnnotationsKt
-keepclassmembers class kotlinx.serialization.json.** {
    *** Companion;
}
-keepclasseswithmembers class kotlinx.serialization.json.** {
    kotlinx.serialization.KSerializer serializer(...);
}
-keep,includedescriptorclasses class io.github.xinghe98.skein.protocol.**$$serializer { *; }
-keepclassmembers class io.github.xinghe98.skein.protocol.** {
    *** Companion;
}
-keepclasseswithmembers class io.github.xinghe98.skein.protocol.** {
    kotlinx.serialization.KSerializer serializer(...);
}
