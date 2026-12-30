#!/usr/bin/env bash
# Builds every Action Tunnel deliverable from source into the release folder next to "source/".
# Needs: Go 1.24+, .NET SDK 8 (builds the .NET Framework 4.7.2 helpers), NSIS 3 (makensis,
# the Windows installer), JDK 17+ with the Android SDK (ANDROID_HOME), python3, tar, dpkg-deb.
set -euo pipefail
VERSION=1.0.22
SRC="$(cd "$(dirname "$0")" && pwd)"
OUT="$(dirname "$SRC")"
export GOTOOLCHAIN=local CGO_ENABLED=0

# Release keys: kept outside the repository, in ../../ActionTunnel-keys. In a cloud session
# they come from the environment variable AT_KEYS_B64 (a base64 tar.gz of that folder,
# set in the environment's settings), so a fresh container can still sign.
KEYS="$(dirname "$OUT")/ActionTunnel-keys"
if [ ! -f "$KEYS/release-private.key" ] && [ -n "${AT_KEYS_B64:-}" ]; then
  echo "== Restoring the release keys from AT_KEYS_B64 into $KEYS"
  mkdir -p "$KEYS" && chmod 700 "$KEYS"
  printf '%s' "$AT_KEYS_B64" | base64 -d | tar xzf - -C "$(dirname "$KEYS")"
  sed -i "s|^storeFile=.*|storeFile=$KEYS/actiontunnel-release.jks|" "$KEYS/keystore.properties"
fi
LDF="-s -w"
# the apps report the version from main.go and build.gradle.kts, and devices compare it with
# the manifest: if they disagree, every update "does not take" (0.8.5)
for f in "$SRC/node/main.go" "$SRC/android/app/build.gradle.kts"; do
  grep -qE "version(Name)? *= *\"$VERSION\"" "$f" || { echo "build.sh: $f does not say version $VERSION" >&2; exit 1; }
done

# the Windows programs are staged outside the published folders: the installer holds them, and
# windows/ offers only the installer
APP="$SRC/windows/bin/app"
rm -rf "$APP"
mkdir -p "$APP" "$OUT/windows"

echo "== Go node / agent / push gateway"
cd "$SRC/node"
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$LDF -H windowsgui" -o "$APP/ActionTunnel.exe" .
GOOS=linux   GOARCH=amd64 go build -trimpath -ldflags "$LDF" -o "$OUT/linux-x64/actiontunnel" .
GOOS=linux   GOARCH=arm64 go build -trimpath -ldflags "$LDF" -o "$OUT/raspberry-pi-arm64/actiontunnel" .

echo "== Standalone Windows guest applet (Voice, Watch Together, Play Together)"
APPLET="$SRC/windows/bin/applet"
rm -rf "$APPLET" "$OUT/windows/ActionTunnelApplet.exe"
mkdir -p "$APPLET"
dotnet build "$SRC/windows/ActionTunnel.Applet" -c Release -p:Version="$VERSION" -o "$APPLET" -nologo -v q
cp "$APPLET/ActionTunnelApplet.exe" "$APP/ActionTunnelApplet.exe"
cp "$APPLET/ActionTunnelApplet.exe" "$OUT/windows/ActionTunnelApplet.exe"

echo "== Portable Remote Desktop tool"
REMOTE="$SRC/windows/bin/remote"
rm -rf "$REMOTE" "$OUT/windows/ActionTunnelRemote.exe"
mkdir -p "$REMOTE"
dotnet build "$SRC/windows/ActionTunnel.Remote" -c Release -p:Version="$VERSION" -o "$REMOTE" -nologo -v q
cp "$REMOTE/ActionTunnelRemote.exe" "$APP/ActionTunnelRemote.exe"
cp "$REMOTE/ActionTunnelRemote.exe" "$OUT/windows/ActionTunnelRemote.exe"

echo "== Windows tray app and sensor helper"
dotnet build "$SRC/windows/ActionTunnel.Desktop" -c Release -p:Version="$VERSION" -o "$APP" -nologo -v q
dotnet build "$SRC/windows/ActionTunnel.Sensors" -c Release -p:Version="$VERSION" -o "$APP" -nologo -v q
rm -f "$APP/"*.pdb "$APP/"*.config.bak
# the patched usbipd-win (built on Windows by .github/workflows/usbipd.yml); a build without it
# makes an installer without the patch
if [ -f "$SRC/thirdparty/usbipd-win/bin/usbipd.exe" ]; then
  mkdir -p "$APP/usbipd-patch"
  cp "$SRC/thirdparty/usbipd-win/bin/"* "$APP/usbipd-patch/"
fi
# WebView2 loader next to the exe as well as in runtimes/
cp "$APP/runtimes/win-x64/native/WebView2Loader.dll" "$APP/" 2>/dev/null || true
rm -f "$OUT/windows/Install.cmd" "$OUT/windows/Uninstall.cmd" "$OUT/windows/"ActionTunnel-*-Setup.exe
# the installer (NSIS): a wizard when run by hand, silent (/S) for remote updates
makensis -V2 -DVERSION="$VERSION" -DAPPDIR="$APP" -DICON="$SRC/assets/icon.ico" \
  -DOUTFILE="$OUT/windows/ActionTunnel-$VERSION-Setup.exe" "$SRC/packaging/windows/ActionTunnel.nsi"

# keep only the previous release's .deb/.spk next to the new one (older ones stay in git history)
prune_old() { ls -1 $1 2>/dev/null | grep -v -e "_${VERSION}_" -e "-${VERSION}-" | sort -V | head -n -1 | xargs -r rm -f; }
prune_old "$OUT/synology/ActionTunnel-*-x86_64.spk"
prune_old "$OUT/linux-x64/actiontunnel_*_amd64.deb"
prune_old "$OUT/raspberry-pi-arm64/actiontunnel_*_arm64.deb"

echo "== Synology package (DSM 7, x86-64)"
T="$(mktemp -d)"
mkdir -p "$T/pkg/bin" "$T/pkg/ui/images" "$T/pkg/app" "$T/spk/scripts" "$T/spk/conf"
cp "$OUT/linux-x64/actiontunnel" "$T/pkg/bin/"
cp "$APPLET/ActionTunnelApplet.exe" "$T/pkg/bin/ActionTunnelApplet.exe"
cp "$REMOTE/ActionTunnelRemote.exe" "$T/pkg/bin/ActionTunnelRemote.exe"
cp "$SRC/packaging/synology/ui-config" "$T/pkg/ui/config"
cp "$SRC/packaging/synology/ActionTunnel.sc" "$T/pkg/app/"
cp "$SRC/packaging/synology/index.cgi" "$T/pkg/ui/" && chmod 755 "$T/pkg/ui/index.cgi"
cp "$SRC/packaging/synology/main.js" "$T/pkg/ui/"   # the DSM application window (0.7.1)
cp -r "$SRC/packaging/synology/texts" "$T/pkg/ui/"
for s in 16 24 32 48 64 72 256; do cp "$SRC/assets/icon-$s.png" "$T/pkg/ui/images/icon_$s.png"; done
(cd "$T/pkg" && tar czf "$T/spk/package.tgz" .)
sed "s/@VERSION@/$VERSION/" "$SRC/packaging/synology/INFO.in" > "$T/spk/INFO"
cp "$SRC/packaging/synology/scripts/"* "$T/spk/scripts/"
cp "$SRC/packaging/synology/conf/"* "$T/spk/conf/"
cp -r "$SRC/packaging/synology/WIZARD_UIFILES" "$T/spk/"
cp "$SRC/assets/icon-64.png" "$T/spk/PACKAGE_ICON.PNG"
cp "$SRC/assets/icon-256.png" "$T/spk/PACKAGE_ICON_256.PNG"
mkdir -p "$OUT/synology"
(cd "$T/spk" && tar cf "$OUT/synology/ActionTunnel-$VERSION-x86_64.spk" INFO package.tgz scripts conf WIZARD_UIFILES PACKAGE_ICON.PNG PACKAGE_ICON_256.PNG)
rm -rf "$T"

echo "== Debian packages (Raspberry Pi arm64, Linux x64)"
for arch in arm64 amd64; do
  T="$(mktemp -d)"
  bin="$OUT/raspberry-pi-arm64/actiontunnel"; dir="$OUT/raspberry-pi-arm64"
  [ "$arch" = amd64 ] && bin="$OUT/linux-x64/actiontunnel" && dir="$OUT/linux-x64"
  mkdir -p "$T/DEBIAN" "$T/usr/bin" "$T/lib/systemd/system"
  cp "$bin" "$T/usr/bin/actiontunnel"
  install -m 644 "$APPLET/ActionTunnelApplet.exe" "$T/usr/bin/ActionTunnelApplet.exe"
  install -m 644 "$REMOTE/ActionTunnelRemote.exe" "$T/usr/bin/ActionTunnelRemote.exe"
  cp "$SRC/packaging/debian/actiontunnel.service" "$T/lib/systemd/system/"
  cp "$SRC/packaging/debian/postinst" "$SRC/packaging/debian/prerm" "$T/DEBIAN/"
  # 0.7.4: tells the cluster "going to sleep" before the machine suspends
  mkdir -p "$T/usr/lib/systemd/system-sleep"
  install -m 755 "$SRC/packaging/debian/system-sleep" "$T/usr/lib/systemd/system-sleep/actiontunnel"
  # 0.8.8: the desktop app (window, tray, menu entry, start at sign-in), GTK + WebKitGTK
  install -D -m 755 "$SRC/linux/actiontunnel-desktop" "$T/usr/bin/actiontunnel-desktop"
  install -D -m 644 "$SRC/packaging/debian/actiontunnel.desktop" "$T/usr/share/applications/actiontunnel.desktop"
  install -D -m 644 "$SRC/packaging/debian/actiontunnel-desktop-autostart.desktop" "$T/etc/xdg/autostart/actiontunnel-desktop.desktop"
  for s in 16 24 32 48 64 128 256 512; do
    install -D -m 644 "$SRC/assets/icon-$s.png" "$T/usr/share/icons/hicolor/${s}x${s}/apps/actiontunnel.png"
  done
  install -D -m 644 "$SRC/assets/shortcut-256.png" "$T/usr/share/icons/hicolor/256x256/apps/actiontunnel-shortcut.png"
  chmod 755 "$T"
  cat > "$T/DEBIAN/control" <<EOF
Package: actiontunnel
Version: $VERSION
Architecture: $arch
Maintainer: Action Tunnel
Section: net
Priority: optional
Suggests: python3-gi, gir1.2-gtk-3.0, gir1.2-webkit2-4.1, gir1.2-ayatanaappindicator3-0.1
Description: Action Tunnel always-on agent
 Wakes PCs, relays connections, indexes folders of sleeping PCs, queues
 transfers, hosts connectors and the self-hosted push gateway.
 On a desktop, the Action Tunnel app (menu > Internet) shows it in a window
 of its own, with a tray icon. It uses GTK and WebKitGTK when installed.
EOF
  dpkg-deb --build --root-owner-group "$T" "$dir/actiontunnel_${VERSION}_${arch}.deb" >/dev/null
  rm -rf "$T"
done

echo "== Android"
cd "$SRC/android"
# signing keys are kept outside the source tree (default: ../../ActionTunnel-keys)
export AT_KEYSTORE_PROPS="${AT_KEYSTORE_PROPS:-$(dirname "$OUT")/ActionTunnel-keys/keystore.properties}"
if [ -f "$AT_KEYSTORE_PROPS" ]; then variant=release; else variant=debug; fi
gradle_task="assemble${variant^}"
(./gradlew ":app:$gradle_task" -q 2>/dev/null || gradle ":app:$gradle_task" -q)
mkdir -p "$OUT/android"
rm -f "$OUT/android/"ActionTunnel-*.apk
cp "app/build/outputs/apk/$variant/app-$variant.apk" "$OUT/android/ActionTunnel-$VERSION.apk"

echo "== Signed update manifest (updates/stable/manifest.json)"
KEY="${AT_RELEASE_KEY:-$(dirname "$OUT")/ActionTunnel-keys/release-private.key}"
if [ -f "$KEY" ]; then
  (cd "$SRC/tools/mkmanifest" && go run . -root "$OUT" -version "$VERSION" -key "$KEY" -notes "${AT_NOTES:-}" \
    -f linux-amd64=linux-x64/actiontunnel \
    -f linux-amd64+applet=windows/ActionTunnelApplet.exe \
    -f linux-arm64=raspberry-pi-arm64/actiontunnel \
    -f linux-arm64+applet=windows/ActionTunnelApplet.exe \
    -f "pkg-android=android/ActionTunnel-$VERSION.apk:Android app" \
    -f "pkg-synology-amd64=synology/ActionTunnel-$VERSION-x86_64.spk:Synology package (DSM 7, x86-64)" \
    -f "pkg-deb-amd64=linux-x64/actiontunnel_${VERSION}_amd64.deb:Debian/Ubuntu package (x64)" \
    -f "pkg-deb-arm64=raspberry-pi-arm64/actiontunnel_${VERSION}_arm64.deb:Raspberry Pi package (arm64)" \
    -f "setup-windows-amd64=windows/ActionTunnel-$VERSION-Setup.exe" \
    -f "pkg-windows=windows/ActionTunnel-$VERSION-Setup.exe:Windows installer")
else
  echo "   release key not found ($KEY): no manifest written, devices will not offer this build"
fi

echo "Done. Deliverables are in $OUT"
