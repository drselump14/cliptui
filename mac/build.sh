#!/bin/sh
# Builds cliptui-panel and wraps it in an app bundle (needed for a stable
# bundle id: single-instance check, Accessibility permission, no Dock icon).
#
#   ./build.sh            -> build/Cliptui Panel.app
set -eu
cd "$(dirname "$0")"

swift build -c release
app="build/Cliptui Panel.app"
rm -rf "$app"
mkdir -p "$app/Contents/MacOS"
cp .build/release/CliptuiPanel "$app/Contents/MacOS/cliptui-panel"
cat > "$app/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>CFBundleIdentifier</key>
    <string>com.dr_selump14.cliptui.panel</string>
    <key>CFBundleName</key>
    <string>Cliptui Panel</string>
    <key>CFBundleExecutable</key>
    <string>cliptui-panel</string>
    <key>CFBundlePackageType</key>
    <string>APPL</string>
    <key>CFBundleShortVersionString</key>
    <string>0.1</string>
    <key>LSMinimumSystemVersion</key>
    <string>14.0</string>
    <key>LSUIElement</key>
    <true/>
</dict>
</plist>
PLIST
codesign --force --sign - "$app"
echo "built $app"
