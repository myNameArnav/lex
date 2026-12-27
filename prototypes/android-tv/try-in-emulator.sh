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
  local v="-f lavfi -i testsrc2=s=1280x720:r=24:d=60 -f lavfi -i sine=440:d=60 -g 48 -pix_fmt yuv420p"
  mkdir -p "$M"/{Direct,Hevc,Dts}\ Clip\ \(2020\)
  ffmpeg -v error $v -c:v libx264 -preset ultrafast -c:a aac "$M/Direct Clip (2020)/Direct Clip (2020).mp4" &
  ffmpeg -v error $v -c:v libx265 -preset ultrafast -x265-params log-level=error -c:a eac3 "$M/Hevc Clip (2020)/Hevc Clip (2020).mkv" &
  ffmpeg -v error $v -c:v libx264 -preset ultrafast -c:a dca -ac 2 -strict -2 "$M/Dts Clip (2020)/Dts Clip (2020).mkv" &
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
U=http://127.0.0.1:8420
PASS=$(openssl rand -hex 12)
T=$(curl -fsS --retry 20 --retry-delay 1 --retry-connrefused -H 'Content-Type: application/json' -d "{\"name\":\"demo\",\"password\":\"$PASS\"}" $U/api/auth/setup | jq -r .token)
get() { curl -fsS -H "Authorization: Bearer $T" "$U$1"; }
curl -fsS -H "Authorization: Bearer $T" -H 'Content-Type: application/json' -d "{\"name\":\"Clips\",\"kind\":\"movies\",\"paths\":[\"$M\"]}" $U/api/admin/libraries || get /api/libraries
for _ in $(seq 60); do [ "$(get '/api/items?limit=10' | jq '.items|length')" = 3 ] && break; sleep 1; done
get '/api/items?limit=10' | jq -c '.items[]|[.id,.title]'
id() { get '/api/items?limit=10' | jq --arg t "$1" '.items[]|select(.title==$t).id'; }

timeout 300 adb wait-for-device
timeout 300 bash -c 'until [ "$(adb shell getprop sys.boot_completed | tr -d "\r")" = 1 ]; do sleep 2; done'
timeout 120 bash -c 'until adb install -r app-debug.apk; do sleep 3; done'
adb logcat -c
A=lex.prototype.tv/.MainActivity
S="--es url http://10.0.2.2:8420 --es name demo --es password $PASS"
shot() { adb exec-out screencap -p >"out/$1.png"; }
fail=0
try() { # name, item title, mode, text the result must have
  adb logcat -c
  adb shell am start -S -n $A $S --el item "$(id "$2")" --es mode "$3" >/dev/null
  if timeout 45 bash -c 'until adb logcat -d -s LexProto | grep "result:" | grep -q "first frame: [0-9]"; do sleep 1; done'; then sleep 4; else echo "NO FIRST FRAME: $1"; fail=1; fi
  shot "$1"
  adb logcat -d -s LexProto AndroidRuntime:E >"out/$1.log"
  grep 'result:' "out/$1.log" | tail -1
  grep -q "$4" "out/$1.log" || { echo "EXPECTED '$4': $1"; fail=1; }
}
adb shell am start -S -n $A >/dev/null; sleep 5; shot 1-sign-in
adb shell am start -S -n $A $S >/dev/null; sleep 9; shot 2-home
adb shell input keyevent KEYCODE_DPAD_CENTER; sleep 3; shot 3-title
try 4-direct-mp4 'Direct Clip' auto 'plan: direct'
try 5-hls-remux 'Hevc Clip' hls 'over HLS'
try 6-auto-hevc 'Hevc Clip' auto 'plan:'
try 7-auto-dts 'Dts Clip' auto 'plan:'
adb shell input keyevent KEYCODE_BACK; sleep 3; shot 8-back
adb logcat -d -s AndroidRuntime:E | grep -A15 FATAL && fail=1
exit $fail
