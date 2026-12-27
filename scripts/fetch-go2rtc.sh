#!/usr/bin/env bash
# ดาวน์โหลด go2rtc v1.9.9 (ตัวส่งภาพ) ไว้ใน bin/ และตรวจ SHA-256 — ถ้ามีอยู่แล้วจะข้าม
set -euo pipefail; cd "$(dirname "$0")/.."; V=v1.9.9; B=https://github.com/AlexxIT/go2rtc/releases/download/$V
mkdir -p bin run
if [ ! -f bin/go2rtc.exe ]; then
  T=$(mktemp -d); curl -fsSL --retry 3 -o "$T/g.zip" $B/go2rtc_win64.zip
  echo "3259a04c402cd22b39092119151140d91b7d9898591c8d94422c6f84eddf7380  $T/g.zip" | sha256sum -c -
  unzip -qo "$T/g.zip" go2rtc.exe -d bin; rm -r "$T"
fi
if [ ! -f bin/go2rtc ]; then
  curl -fsSL --retry 3 -o bin/go2rtc.part $B/go2rtc_linux_amd64
  echo "aca941066c816cd69f4d689bf556f924057f5087449c2fdd7d5854d9aaec8ea9  bin/go2rtc.part" | sha256sum -c -
  mv bin/go2rtc.part bin/go2rtc; chmod +x bin/go2rtc
fi
cp -f bin/go2rtc* run/
echo OK
