# R8 (full mode) rules for Kourassa. Most libraries ship their own consumer rules
# (kotlinx.serialization, OkHttp, Room, WorkManager, Firebase).

# Keep line numbers for readable crash stack traces; hide source file names.
-keepattributes SourceFile,LineNumberTable
-renamesourcefileattribute SourceFile
