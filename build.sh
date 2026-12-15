#!/bin/sh
# Build the Windows app and installer. Usage: ./build.sh 1.3.0 [owner/repo]
set -e
VER="$1"; REPO="$2"
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui -X main.version=$VER -X main.updateRepo=$REPO" -o dist/VFR-METAR-Map.exe .
sed -i "s/^!define VER \".*\"/!define VER \"$VER\"/" installer.nsi
makensis -V2 installer.nsi
cp README.txt dist/
(cd dist && rm -f VFR-METAR-Map-Setup.zip && zip -q -9 VFR-METAR-Map-Setup.zip VFR-METAR-Map-Setup.exe README.txt)
