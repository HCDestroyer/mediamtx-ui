# The booth's page calls these by name.
-keepclassmembers class com.nodo.radio.ui.PageBridge {
    @android.webkit.JavascriptInterface <methods>;
}
# The encoders' libraries find these by name.
-keepclasseswithmembers class com.nodo.radio.mobile.** {
    native <methods>;
}
