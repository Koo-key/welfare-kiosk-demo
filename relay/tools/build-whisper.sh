#!/usr/bin/env bash
# 이 컴퓨터 안 음성 인식 프로그램(whisper.cpp 의 whisper-server.exe)을 윈도우용으로 만들기.
# build.sh 가 부릅니다. 결과: tools/whisper-out/whisper-server.exe, LICENSE-whisper.cpp.txt
# 필요: git, cmake, x86_64-w64-mingw32-g++-posix (우분투: apt install g++-mingw-w64-x86-64-posix cmake)
set -euo pipefail
cd "$(dirname "$0")"
TAG=v1.9.6
out=whisper-out
if [ -f "$out/whisper-server.exe" ] && [ "$(cat "$out/version" 2>/dev/null)" = "$TAG" ]; then exit 0; fi
work=$(mktemp -d)
git -c advice.detachedHead=false clone -q --depth 1 --branch "$TAG" https://github.com/ggml-org/whisper.cpp "$work/src"
# 옛 mingw 헤더에 없는 윈도우 정의를 채워 줌
cat > "$work/shim.h" <<'H'
#ifdef _WIN32
#include <windows.h>
#ifndef THREAD_POWER_THROTTLING_CURRENT_VERSION
#define THREAD_POWER_THROTTLING_CURRENT_VERSION 1
#define THREAD_POWER_THROTTLING_EXECUTION_SPEED 0x1
typedef struct _THREAD_POWER_THROTTLING_STATE { ULONG Version; ULONG ControlMask; ULONG StateMask; } THREAD_POWER_THROTTLING_STATE;
#endif
#endif
H
# 인텔 N100 에 맞춤: AVX2 까지만 (AVX-512 없음)
cmake -S "$work/src" -B "$work/build" -DCMAKE_SYSTEM_NAME=Windows -DCMAKE_SYSTEM_PROCESSOR=x86_64 \
  -DCMAKE_C_COMPILER=x86_64-w64-mingw32-gcc-posix -DCMAKE_CXX_COMPILER=x86_64-w64-mingw32-g++-posix \
  -DCMAKE_BUILD_TYPE=Release -DBUILD_SHARED_LIBS=OFF -DGGML_NATIVE=OFF \
  -DGGML_AVX=ON -DGGML_AVX2=ON -DGGML_FMA=ON -DGGML_F16C=ON -DGGML_OPENMP=OFF -DWHISPER_BUILD_TESTS=OFF \
  -DCMAKE_C_FLAGS="-include $work/shim.h" -DCMAKE_EXE_LINKER_FLAGS="-static -static-libgcc -static-libstdc++" > "$work/cmake.log" 2>&1
cmake --build "$work/build" -j"$(nproc)" --target whisper-server -- VERBOSE=1 > "$work/build.log"
grep -q -- "-mavx2" "$work/build.log" || { echo "AVX2 로 빌드되지 않았어요. 중단"; exit 1; }
grep -q "Unknown CPU architecture" "$work/cmake.log" && { echo "CPU 종류를 못 알아봄. 중단"; exit 1; } || true
mkdir -p "$out"
cp "$work/build/bin/whisper-server.exe" "$out/"
x86_64-w64-mingw32-strip "$out/whisper-server.exe"
cp "$work/src/LICENSE" "$out/LICENSE-whisper.cpp.txt"
echo "$TAG" > "$out/version"
rm -rf "$work"
echo "whisper-server.exe ($TAG) 만듦"
