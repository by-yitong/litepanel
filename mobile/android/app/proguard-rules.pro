# Flutter 嵌入层引用 Play Core(动态特性/延迟组件,仅 Play 商店分发用),
# 本应用不打包该库,R8 报缺类——官方推荐直接 dontwarn
-dontwarn com.google.android.play.core.**
