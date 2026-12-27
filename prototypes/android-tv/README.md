# PROTOTYPE: Lex on Android TV (throwaway)

Not production code, and not meant to be merged. It answers one question:

> Is a native Android TV app for Lex worth having, judged by using it on a real TV?

An earlier version showed that a real TV plays nearly every file straight from Lex, and the rest over HLS.
This one can be used with the remote: find the server, sign in, browse, search and watch.

- `java/lex/prototype/tv`: browsing and talking to Lex.
- `java/app/plonk/tv`: the player from [Plonk](https://github.com/myNameArnav/plonk) (MIT), changed a little.
  `Session.kt` and `Host.java` there connect it to Lex.

GitHub Actions builds the APK and tries it in an emulator (`try-in-emulator.sh`). By hand, on a computer
with the Android SDK, JDK 17+ and Gradle 9.1+ (not on the Pi):

    gradle assembleDebug
    adb install -r app/build/outputs/apk/debug/app-debug.apk
    adb logcat -s LexProto
    adb uninstall lex.prototype.tv     # when done
