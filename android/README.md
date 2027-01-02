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

A sign-in can have several addresses for one server. `Reach` in `core` picks the one to use, and `Seal` makes sure that
the same server answers there before anything is sent: once the app has the server's key, it speaks only TLS with that
key at `http` addresses, and asks for a signed proof at `https` ones. Make calls through `Graph.http`, which sends them
to the address in use; `Graph.plain` is for servers nobody is signed in to.

## Releases

Every Lex release has the app as `lex-android.apk`. It is only built again when something in the app changed since the
last release; otherwise the release gets the same file as the one before. So the app's version, from
`internal/version/VERSION`, is that of the release it last changed in. The `android-build` and `android` jobs in
`container.yml` do this.

Releases are signed with Lex's own key, whose certificate has the SHA-256 in `signing-cert.sha256`. To check a download:

    apksigner verify --print-certs lex-android.apk

## Build

You need JDK 21 and the Android SDK.

    ./gradlew assembleDebug             # app/build/outputs/apk/debug/app-debug.apk
    ./gradlew assembleRelease           # small and fast; signed with your own debug key
    ./gradlew testDebugUnitTest lintDebug

Release builds run on Arm only, 32-bit and 64-bit. On an x86 emulator or Chromebook, use a debug build.

`-PidSuffix=.mine` gives a build its own id, so that it can sit beside the installed one.

Debug builds can sign in over adb. On a phone:

    adb shell am start -n io.github.mynamearnav.lex/.DevActivity --es url http://10.0.2.2:8420 --es name demo --es password … --el play 12

On a TV, start `io.github.mynamearnav.lex/.tv.MainActivity` with `--es url`, `--es name`, `--es password` and `--el item`.

`tools/icons.py` turns Lucide icons into drawables. `tools/check-design.py` finds sizes, corners and colours that
aren't in [the design guide](../docs/design.md#the-android-apps).
