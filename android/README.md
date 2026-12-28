# Lex for Android

One app for phones, tablets and Android TV. Android opens the right screens by itself.

- `core`: what both share, with no screens in it. The API client and its models, sign-in and the saved account,
  finding a server, settings, the icons, the words for what went wrong, and the player: what to ask Lex for,
  what to do when it fails, tracks, subtitles, progress, and what comes next. Fix a bug here and it is fixed on both.
- `app`: phones and tablets, in Jetpack Compose. Also the app itself: its name, icon, version and signing.
- `tv`: the screens for a TV and its remote. The player's screen is from [Plonk](https://github.com/myNameArnav/plonk)
  (MIT, in `app.plonk.tv`).

`Playback` in `core` runs the player on both. The phone's `PlaybackService` and the TV's `TvPlayer` own the ExoPlayer and
decide what only one of them needs: the notification and background playback there, the remote and night mode here.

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

`tools/icons.py` turns Lucide icons into drawables. `tools/check-design.py` finds sizes, corners and colours that
aren't in [the design guide](../docs/design.md#the-android-apps).
