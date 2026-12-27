#!/usr/bin/env bash
# PROTOTYPE: runs the APK in an Android TV emulator against a released Lex
# with generated clips. For the workflow's runner only.
set -euo pipefail
mkdir -p out "$RUNNER_TEMP/media"
M=$RUNNER_TEMP/media
SDK=$ANDROID_HOME
export ANDROID_AVD_HOME=$HOME/.android/avd
mkdir -p "$ANDROID_AVD_HOME"
PATH=$SDK/platform-tools:$SDK/emulator:$SDK/cmdline-tools/latest/bin:$PATH
echo 'KERNEL=="kvm", GROUP="kvm", MODE="0666", OPTIONS+="static_node=kvm"' | sudo tee /etc/udev/rules.d/99-kvm.rules >/dev/null
sudo udevadm control --reload-rules; sudo udevadm trigger --name-match=kvm

emulator_up() {
  set +o pipefail
  yes | sdkmanager --install emulator platform-tools 'system-images;android-34;android-tv;x86' >out/sdk.log 2>&1
  echo no | avdmanager create avd -n tv -k 'system-images;android-34;android-tv;x86' -d tv_1080p >>out/sdk.log 2>&1
  nohup emulator -avd tv -no-window -no-audio -no-boot-anim -no-snapshot -gpu swiftshader_indirect -memory 3072 >out/emulator.log 2>&1 &
}
clips() {
  sudo apt-get update -q >out/apt.log 2>&1
  sudo apt-get install -yq ffmpeg >>out/apt.log 2>&1
  local v="-f lavfi -i testsrc2=s=1280x720:r=24:d=60 -f lavfi -i sine=440:d=60" q="-g 48 -pix_fmt yuv420p -c:v libx264 -preset ultrafast"
  mkdir -p "$M/films"/{Direct,Hevc,Dts}\ Clip\ \(2020\) "$M/shows/Demo Show/Season 01"
  printf '1\n00:00:01,000 --> 00:00:58,000\nA plain subtitle\n' >"$M/a.srt"
  ffmpeg -v error -i "$M/a.srt" "$M/a.ass"
  sed -i 's/A plain subtitle/{\\an8\\fs30\\c\&H00FFFF\&}A styled subtitle/' "$M/a.ass"
  printf ';FFMETADATA1\n[CHAPTER]\nTIMEBASE=1/1\nSTART=0\nEND=5\ntitle=Cold open\n[CHAPTER]\nTIMEBASE=1/1\nSTART=5\nEND=25\ntitle=Intro\n[CHAPTER]\nTIMEBASE=1/1\nSTART=25\nEND=60\ntitle=Story\n' >"$M/c.txt"
  ffmpeg -v error $v $q -c:a aac "$M/films/Direct Clip (2020)/Direct Clip (2020).mp4" &
  ffmpeg -v error $v -g 48 -pix_fmt yuv420p -c:v libx265 -preset ultrafast -x265-params log-level=error -c:a eac3 "$M/films/Hevc Clip (2020)/Hevc Clip (2020).mkv" &
  # What the TV can't decode, with a second sound and both kinds of subtitles.
  ffmpeg -v error $v -f lavfi -i sine=880:d=60 -i "$M/a.srt" -i "$M/a.ass" -map 0 -map 1 -map 2 -map 3 -map 4 $q -c:a dca -ac 2 -strict -2 -c:s:0 srt -c:s:1 ass \
    -metadata:s:a:0 language=eng -metadata:s:a:1 language=jpn -metadata:s:s:0 language=eng -metadata:s:s:1 language=jpn "$M/films/Dts Clip (2020)/Dts Clip (2020).mkv" &
  for n in 1 2 3; do
    ffmpeg -v error $v -i "$M/a.srt" -i "$M/a.ass" -i "$M/c.txt" -map 0 -map 1 -map 2 -map 3 -map_metadata 4 -map_chapters 4 $q -c:a aac -c:s:0 srt -c:s:1 ass \
      -metadata:s:a:0 language=eng -metadata:s:s:0 language=eng -metadata:s:s:1 language=jpn "$M/shows/Demo Show/Season 01/Demo Show - S01E0$n - Part $n.mkv" &
  done
  wait
}
server() {
  gh release download v0.1.8 -p lex-linux-amd64.tar.gz -p checksums.txt -D "$RUNNER_TEMP"
  (cd "$RUNNER_TEMP" && sha256sum -c --ignore-missing checksums.txt && tar -xzf lex-linux-amd64.tar.gz)
}
emulator_up & a=$!
clips & b=$!
server & c=$!
wait $a; wait $b; wait $c

LEX=$(find "$RUNNER_TEMP/lex" -type f -name lex -perm -u+x | head -1)
LEX_FFMPEG=$RUNNER_TEMP/lex/bin/ffmpeg LEX_FFPROBE=$RUNNER_TEMP/lex/bin/ffprobe LEX_ADDR=0.0.0.0:8420 LEX_DATA=$RUNNER_TEMP/data nohup "$LEX" >out/lex.log 2>&1 &
LEXPID=$!
U=http://127.0.0.1:8420
PASS=$(openssl rand -hex 12)
T=$(curl -fsS --retry 20 --retry-delay 1 --retry-connrefused -H 'Content-Type: application/json' -d "{\"name\":\"demo\",\"password\":\"$PASS\"}" $U/api/setup | jq -r .token)
get() { curl -fsS -H "Authorization: Bearer $T" "$U$1"; }
add() { curl -fsS -H "Authorization: Bearer $T" -H 'Content-Type: application/json' -d "{\"name\":\"$1\",\"kind\":\"$2\",\"paths\":[\"$M/$3\"]}" $U/api/admin/libraries; echo; }
add Films movies films; add Shows shows shows
list() { get "/api/items?limit=20${1-}"; }
for _ in $(seq 60); do [ "$(list | jq '.items|length')" = 4 ] && [ "$(list '&kind=episode' | jq '.items|length')" = 3 ] && break; sleep 1; done
{ list; list '&kind=episode'; } | jq -c '.items[]|[.id,.kind,.title]'
id() { list "$2" | jq --arg t "$1" '[.items[]|select(.title|contains($t))][0].id'; }

timeout 300 adb wait-for-device
timeout 300 bash -c 'until [ "$(adb shell getprop sys.boot_completed | tr -d "\r")" = 1 ]; do sleep 2; done'
timeout 120 bash -c 'until adb install -r app-debug.apk; do sleep 3; done'
adb logcat -c
A=lex.prototype.tv/.MainActivity
S="--es url http://10.0.2.2:8420 --es name demo --es password $PASS"
shot() { adb exec-out screencap -p >"out/$1.png"; }
fail=0
bad() { echo "FAILED: $1"; fail=1; }
key() { for k in "$@"; do adb shell input keyevent "KEYCODE_$k"; sleep 0.7; done; }
logged() { timeout "$2" bash -c "until adb logcat -d -s LexProto | grep -qE '$1'; do sleep 1; done" || bad "no '$1'"; }
play() { # item, more arguments
  adb logcat -c
  adb shell am start -S -n $A $S --el item "$@" >/dev/null
  logged 'first frame: [0-9]' 45
}
keep() { shot "$1"; adb logcat -d -s LexProto AndroidRuntime:E >"out/$1.log"; grep -E 'play:|result:|subtitles:|stopped:|failed' "out/$1.log" | sed "s/.*LexProto: /  $1: /" || true; grep -A15 FATAL "out/$1.log" && bad "crash in $1"; true; }

# By hand, as someone would the first time.
adb shell settings put secure show_ime_with_hard_keyboard 0
adb shell am start -S -n $A >/dev/null; sleep 2; shot 01-looking
logged 'found [1-9]' 30; sleep 1; keep 02-found
key DPAD_CENTER; sleep 1; adb shell input text demo; key TAB; adb shell input text "$PASS"; sleep 1; keep 03-sign-in
key ENTER; logged 'home: [1-9]' 20; sleep 4; keep 04-home
key DPAD_RIGHT; sleep 1; shot 05-home-focus
key DPAD_UP DPAD_UP; sleep 1; shot 06-home-top
key DPAD_CENTER; sleep 4; keep 07-library
key DPAD_CENTER; sleep 4; keep 08-film
key BACK; sleep 2; shot 09-library-back
key BACK; sleep 2
adb shell am start -S -n $A >/dev/null; logged 'home: [1-9]' 20; sleep 3; keep 10-still-signed-in

# A show: its page, intro, menus, and the next episode by itself.
E1=$(id 'Part 1' '&kind=episode')
play "$E1"; sleep 8; keep 11-intro
key DPAD_CENTER; sleep 2; keep 12-skipped
key DPAD_DOWN; sleep 1; shot 13-controls
key CAPTIONS; sleep 1; shot 14-subtitle-menu
key DPAD_DOWN DPAD_DOWN DPAD_CENTER; sleep 6; keep 15-styled
key BACK; sleep 3; keep 16-after-playing
key DPAD_DOWN DPAD_CENTER; sleep 4; shot 17-resume-page
play "$E1" --ei from 15; sleep 30; shot 18-up-next
logged 'first frame.*' 5; timeout 45 bash -c 'until [ "$(adb logcat -d -s LexProto | grep -c "first frame")" -ge 2 ]; do sleep 1; done' || bad 'next episode'
sleep 2; keep 19-next-episode
list '&kind=episode' | jq -e '.items[]|select(.title|contains("Part 1")).userData.played' >/dev/null || bad 'Part 1 is not marked watched'
key HOME; sleep 5; adb logcat -d -s LexProto | grep -q 'stopped:' || bad 'Home did not stop playback'

# Converted by Lex: sound and subtitles come from the server.
D=$(id 'Dts Clip' ''); play "$D" --ei from 0; sleep 3; keep 20-dts
grep -q 'over HLS' out/20-dts.log || bad 'DTS was not converted'
key CAPTIONS; sleep 1; shot 21-hls-subtitles
key DPAD_DOWN DPAD_CENTER; logged 'subtitles: stream' 30; sleep 5; keep 22-hls-subtitles-on
key MEDIA_AUDIO_TRACK; sleep 1; shot 23-hls-sound
key DPAD_DOWN DPAD_CENTER; sleep 8; keep 24-hls-other-sound
[ "$(grep -c 'play:' out/24-hls-other-sound.log)" = 2 ] || bad 'sound was not switched'
key BACK; sleep 1; key BACK; sleep 2
play "$(id 'Direct Clip' '')" --ei from 32; sleep 4; keep 25-direct
key BACK; sleep 3; shot 25-home-resume
list '' | jq -e '.items[]|select(.title|contains("Direct")).userData.position>=32' >/dev/null || bad 'no resume point'
play "$(id 'Hevc Clip' '')"; sleep 4; keep 26-hevc
get '/api/items?limit=20&kind=episode' | jq -c '.items[]|[.title,.userData]'
# Someone who presses anything. This may sign out, so it signs in again after.
adb logcat -b crash -c
adb shell monkey -p lex.prototype.tv --pct-touch 0 --pct-motion 0 --pct-trackball 0 --pct-appswitch 0 --pct-anyevent 0 --pct-rotation 0 --pct-pinchzoom 0 --pct-flip 0 --pct-nav 55 --pct-majornav 30 --pct-syskeys 15 --throttle 50 -s 7 2500 >out/monkey.log 2>&1 || bad 'random keys'
grep -E 'CRASH|NOT RESPONDING' out/monkey.log && bad 'random keys broke it'
adb logcat -b crash -d >out/crash.log; grep -q 'Process: lex' out/crash.log && bad 'crashed'
play "$(id 'Direct Clip' '')" --ei from 5; sleep 2; key BACK; sleep 1; key BACK; sleep 1
# The server goes away.
adb shell am start -S -n $A >/dev/null; logged 'home: [1-9]' 20; sleep 3
kill "$LEXPID"; sleep 1
key DPAD_CENTER; sleep 4; shot 27-page-offline
adb shell am start -S -n $A >/dev/null; sleep 6; keep 28-home-offline
adb shell dumpsys meminfo lex.prototype.tv | grep -E 'TOTAL|Graphics|Native Heap' | head -4
grep -E 'play:|WARN|ERROR' out/lex.log | tail -20 || true
exit $fail
