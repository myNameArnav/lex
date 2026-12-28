# Lex for Android

One app for phones, tablets and Android TV. Android opens the right screens by itself.

- `app`: phones and tablets, in Jetpack Compose. Also the app itself: its name, icon, version and signing.
- `tv`: the screens for a TV and its remote, and the player from [Plonk](https://github.com/myNameArnav/plonk)
  (MIT, in `app.plonk.tv`). Both have their own code for talking to Lex and for playback. New work should
  bring them closer together, not further apart.

The version comes from `internal/version/VERSION`, so the app is released with the server.

## Build

You need JDK 21 and the Android SDK.

    ./gradlew assembleDebug             # app/build/outputs/apk/debug/app-debug.apk
    ./gradlew assembleRelease           # small and fast; signed with your own debug key for now
    ./gradlew testDebugUnitTest lintDebug

`-PidSuffix=.mine` gives a build its own id, so that it can sit beside the installed one.

Debug builds can sign in over adb. On a phone:

    adb shell am start -n io.github.mynamearnav.lex/.DevActivity --es url http://10.0.2.2:8420 --es name demo --es password … --el play 12

On a TV, start `io.github.mynamearnav.lex/.tv.MainActivity` with `--es url`, `--es name`, `--es password` and `--el item`.

`tools/icons.py` turns Lucide icons into drawables.
