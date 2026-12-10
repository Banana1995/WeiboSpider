#!/bin/sh
# 重新打包一个可直接安装的调试版 APK。
#
# 环境要求：
#   brew install --cask android-commandlinetools
#   sdkmanager "platform-tools" "platforms;android-36" "build-tools;36.0.0"
#   brew install openjdk@21
set -eu
cd "$(dirname "$0")"

export ANDROID_HOME="${ANDROID_HOME:-/opt/homebrew/share/android-commandlinetools}"
export ANDROID_SDK_ROOT="$ANDROID_HOME"

# Capacitor 8 的 Android 模块按 Java 21 编译，JDK 17 会直接失败。
if [ -z "${JAVA_HOME:-}" ]; then
  for candidate in \
    /opt/homebrew/opt/openjdk@21/libexec/openjdk.jdk/Contents/Home \
    /Library/Java/JavaVirtualMachines/temurin-21.jdk/Contents/Home \
    /Library/Java/JavaVirtualMachines/*21*/Contents/Home; do
    if [ -d "$candidate" ]; then
      JAVA_HOME="$candidate"
      break
    fi
  done
fi
if [ -z "${JAVA_HOME:-}" ]; then
  echo "未找到 JDK 21，请先 brew install openjdk@21" >&2
  exit 1
fi
export JAVA_HOME

npx cap sync android
cd android
./gradlew assembleDebug
echo
echo "APK: $(pwd)/app/build/outputs/apk/debug/app-debug.apk"
