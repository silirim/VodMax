#!/bin/sh
# Builds the VodMax server for the app ("Usa questo dispositivo da solo")
# into app/src/main/jniLibs, one per Android architecture. Needs Go and
# the Android NDK (sdk.dir in local.properties, or ANDROID_HOME).
set -e
cd "$(dirname "$0")"
SDK=${ANDROID_HOME:-$(sed -n 's/^sdk.dir=//p' local.properties)}
NDK=$(ls -d "$SDK"/ndk/* | sort -V | tail -1)
CC_DIR=$NDK/toolchains/llvm/prebuilt/linux-x86_64/bin
# Android 8-10 kill the process on syscalls they do not know (statx, 64-bit
# time) instead of failing them: build with a copy of SQLite's C library whose
# syscalls fail those with ENOSYS, so it falls back (libc-syscall.go.txt).
PATCH=$(mktemp -d); trap 'chmod -R u+w "$PATCH"; rm -rf "$PATCH"' EXIT
LIBC=$(cd ../.. && go list -m -f '{{.Dir}}' modernc.org/libc)
cp -r "$LIBC" "$PATCH/libc" && chmod -R u+w "$PATCH/libc"
sed -i 's/unix\.Syscall\(6\{0,1\}\)(/androidSyscall\1(/g' "$PATCH/libc/syscall_musl.go"
grep -q androidSyscall6 "$PATCH/libc/syscall_musl.go" || { echo "libc-syscall: syscall_musl.go has changed, review the patch" >&2; exit 1; }
cp libc-syscall.go.txt "$PATCH/libc/syscall_android_vodmax.go"
cp ../../go.mod ../../go.sum "$PATCH/"
(cd ../.. && go mod edit -modfile="$PATCH/go.mod" -replace=modernc.org/libc="$PATCH/libc")
for target in arm64:arm64-v8a:aarch64-linux-android24 arm:armeabi-v7a:armv7a-linux-androideabi24 amd64:x86_64:x86_64-linux-android24; do
  arch=${target%%:*}; rest=${target#*:}; abi=${rest%%:*}; cc=${rest#*:}
  mkdir -p app/src/main/jniLibs/$abi
  # cgo: the system resolver and Android's own linker.
  (cd ../.. && CGO_ENABLED=1 GOOS=android GOARCH=$arch GOARM=7 CC=$CC_DIR/$cc-clang \
    go build -modfile="$PATCH/go.mod" -trimpath -ldflags="-s -w -X main.version=${VERSION:-dev}" -o clients/android/app/src/main/jniLibs/$abi/libvodmax.so ./cmd/vodmax-server)
  echo "$abi: $(du -h app/src/main/jniLibs/$abi/libvodmax.so | cut -f1)"
done
