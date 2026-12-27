# PROTOTYPE: Lex on Android TV (throwaway)

Not production code, and not meant to be merged. It answers one question:

> Which files does a real Android TV play straight from Lex, and does HLS work for the rest?

Sign in, pick a title, and play it as Auto, forced Direct or forced HLS. Every
attempt shows (and logs) the server's plan, the decoders used, the time to the
first frame, dropped frames and errors. **Results** on Home lists them all.
Nothing is stored on the TV: the sign-in and the results are gone when it closes.
Playing does update resume points on the server, as any Lex player does.

Build it on a computer with the Android SDK, JDK 17+ and Gradle 9.1+ (not on the Pi):

    gradle assembleDebug
    adb connect <tv>:5555
    adb install -r app/build/outputs/apk/debug/app-debug.apk
    adb shell am start -n lex.prototype.tv/.MainActivity --es url http://<lex>:8420
    adb logcat -s LexProto
    adb uninstall lex.prototype.tv     # when done
