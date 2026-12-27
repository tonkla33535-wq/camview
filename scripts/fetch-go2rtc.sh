#!/usr/bin/env bash
# ดาวน์โหลด go2rtc v1.9.9 (ตัวส่งภาพ) ไว้ใน bin/ — ถ้ามี bin/go2rtc.exe อยู่แล้วจะข้าม
set -e; cd "$(dirname "$0")/.."; V=v1.9.9; B=https://github.com/AlexxIT/go2rtc/releases/download/$V
[ -f bin/go2rtc.exe ] || { curl -L -o /tmp/g.zip $B/go2rtc_win64.zip && unzip -o /tmp/g.zip go2rtc.exe -d bin; }
[ -f bin/go2rtc ] || { curl -L -o bin/go2rtc $B/go2rtc_linux_amd64 && chmod +x bin/go2rtc; }
mkdir -p run; cp -f bin/go2rtc* run/ 2>/dev/null || true
echo OK
