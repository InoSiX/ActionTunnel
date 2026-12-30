#!/usr/bin/env python3
"""Draws the pop-out window icons: a silver-framed dark symbol with the app logo at the bottom
right, as on the Remote Desktop icon (assets/shortcut.ico). The logo covers that corner, so each
symbol carries what tells it apart at the top left. Needs Node with Playwright, and Pillow.

    python3 source/tools/popicons/make.py [preview.png]
"""
import base64, pathlib, subprocess, sys, tempfile
from PIL import Image, ImageDraw, ImageFont

SRC = pathlib.Path(__file__).resolve().parents[2]
OUT = SRC / "windows/ActionTunnel.Desktop/popicons"
SIZES = [16, 20, 24, 32, 40, 48, 64, 128, 256]
S, D = "#d1d3d7", "#27292d"  # frame and face, as on shortcut.ico


def box(x, y, w, h, r=18):
    return f'<rect x="{x}" y="{y}" width="{w}" height="{h}" rx="{r}" fill="{D}" stroke="{S}" stroke-width="14"/>'


def shape(d):
    return f'<path d="{d}" fill="{D}" stroke="{S}" stroke-width="14" stroke-linejoin="round"/>'


def line(d, w=16):
    return f'<path d="{d}" fill="none" stroke="{S}" stroke-width="{w}" stroke-linecap="round" stroke-linejoin="round"/>'


def solid(d):
    return f'<path d="{d}" fill="{S}"/>'


def dot(x, y, r):
    return f'<circle cx="{x}" cy="{y}" r="{r}" fill="{S}"/>'


FOLDER = shape("M14 44q0-18 18-18h56l24 28h96q18 0 18 18v110q0 18-18 18H32q-18 0-18-18z")
PANEL = box(14, 22, 212, 170)

ICONS = {
    "chat": shape("M36 26h172q22 0 22 22v100q0 22-22 22H96l-58 52v-52h-2q-22 0-22-22V48q0-22 22-22z")
    + line("M54 74h120M54 112h62"),
    "voice": box(68, 14, 90, 144, 45) + line("M94 54h38M94 86h38")
    + line("M34 104v6c0 46 36 82 79 82s79-36 79-82v-6M113 196v36M72 234h82", 15),
    "watch": box(14, 82, 212, 122, 14) + shape("M14 62L212 16l10 40L24 102z")
    + line("M62 54l24 30M118 41l24 30", 14) + solid("M54 114l52 32-52 32z"),
    "playhost": PANEL + dot(70, 76, 25) + solid("M32 160q0-52 38-52t38 52z")
    + dot(160, 70, 23) + solid("M124 140q4-42 36-42t38 42z"),
    "share": PANEL + line("M100 192v34M62 228h84", 15) + line("M58 140l68-68M76 68h54v54", 20),
    "phone": box(36, 10, 126, 232, 24) + line("M82 34h34", 12),
    "shell": PANEL + line("M48 62l42 34-42 34M104 134h46", 18),
    "monitor": PANEL + line("M30 112h30l22-52 30 96 24-62 14 18h58", 14),
    "tile": box(16, 18, 96, 96, 14) + box(136, 18, 96, 96, 14) + box(16, 138, 96, 96, 14)
    + box(136, 138, 96, 96, 14) + line("M38 82l18-22 16 12 20-28", 12),
    "addon": shape("M22 62h58c-14-64 82-64 68 0h58v58c58-14 58 80 0 66v44H22v-58c58 14 58-80 0-66z"),
    "dsm": box(30, 16, 180, 212, 20) + line("M62 58h80M62 96h80M62 134h40") + dot(172, 58, 11) + dot(172, 96, 11),
    "usbpad": shape("M70 48h116c46 0 68 74 58 134-8 42-44 40-66 0l-10-14H88l-10 14c-22 40-58 42-66 0-10-60 12-134 58-134z")
    + line("M72 78v52M46 104h52", 17) + dot(178, 86, 14),
    "folder": FOLDER + line("M44 92h150", 14),
    "xfer": FOLDER + line("M46 100h104M122 74l30 26-30 26", 17) + line("M150 152H60M82 130l-26 22 26 22", 15),
    "transfers": PANEL + line("M70 162V62M36 94l34-34 34 34M152 52v96M118 118l34 34 34-34", 18),
    "media": PANEL + solid("M58 48l104 60-104 60z"),
    "dupes": box(64, 14, 140, 174, 14) + box(20, 58, 140, 174, 14) + line("M48 100h82M48 134h50", 14),
    "usage": f'<circle cx="116" cy="118" r="100" fill="{D}" stroke="{S}" stroke-width="14"/>'
    + solid("M104 106V30a88 88 0 0 0-76 76z") + line("M116 118V18M116 118H16", 12),
    "site": f'<circle cx="116" cy="118" r="100" fill="{D}" stroke="{S}" stroke-width="14"/>'
    + line("M18 90h196M18 150h90M116 18c-66 62-66 138 0 200M116 18c42 40 52 80 46 108", 12),
    "sharepick": PANEL + line("M44 62h140M44 108h140", 14) + dot(150, 62, 22) + dot(76, 108, 22),
    "web": PANEL + line("M18 70h204", 14) + dot(46, 46, 10) + dot(78, 46, 10) + dot(110, 46, 10)
    + line("M46 108h70M46 144h40", 14),
    "qbittorrent": f'<circle cx="116" cy="118" r="102" fill="{D}" stroke="{S}" stroke-width="14"/>'
    + line("M92 58v106M92 76a27 27 0 1 0 0 38", 17) + line("M128 40v88M128 92a26 26 0 1 1 0 36", 17),
    "octoprint": box(20, 14, 200, 216, 16) + line("M24 58h192", 14) + solid("M62 60h60v34l-30 30-30-30z")
    + line("M44 186h70", 18),
    "asus": line("M46 106L24 22M116 102V16M186 106l22-84", 15) + box(14, 104, 212, 92, 16)
    + dot(48, 138, 10) + dot(80, 138, 10),
    "pihole": shape("M118 62c-58 0-98 36-98 86s44 90 98 90 98-40 98-90-40-86-98-86z")
    + line("M118 60C108 26 82 12 46 16c6 34 34 48 72 44M122 60c6-30 30-48 68-44-4 32-28 46-68 44", 13)
    + dot(70, 122, 17) + dot(58, 172, 17),
    "clip": box(26, 32, 176, 200, 18) + box(72, 14, 84, 42, 10) + line("M62 92h100M62 128h50"),
}

LOGO = "data:image/png;base64," + base64.b64encode((SRC / "assets/icon-1024.png").read_bytes()).decode()


def svg(body):
    return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 256 256" width="1024" height="1024">{body}'
            f'<image href="{LOGO}" x="90" y="101" width="166" height="166" '
            'style="filter:drop-shadow(0 0 7px rgba(0,0,0,.6))"/></svg>')


# renders each <name>.svg in the folder given to <name>.png
RENDER = """
const fs = require('fs'), path = require('path'), { chromium } = require('playwright');
(async () => {
  const dir = process.argv[1], browser = await chromium.launch();
  const page = await browser.newPage({ viewport: { width: 1024, height: 1024 } });
  for (const f of fs.readdirSync(dir).filter(f => f.endsWith('.svg'))) {
    await page.setContent('<body style="margin:0">' + fs.readFileSync(path.join(dir, f), 'utf8'), { waitUntil: 'load' });
    await page.screenshot({ path: path.join(dir, f.replace('.svg', '.png')), omitBackground: true });
  }
  await browser.close();
})();
"""


def main():
    OUT.mkdir(exist_ok=True)
    made = {}
    with tempfile.TemporaryDirectory() as tmp:
        tmp = pathlib.Path(tmp)
        for name, body in ICONS.items():
            (tmp / f"{name}.svg").write_text(svg(body))
        subprocess.run(["node", "-e", RENDER, str(tmp)], check=True)
        for name in ICONS:
            im = Image.open(tmp / f"{name}.png").convert("RGBA").resize((256, 256), Image.LANCZOS)
            im.save(OUT / f"{name}.ico", sizes=[(s, s) for s in SIZES])
            made[name] = im
    if len(sys.argv) > 1:
        preview(made, sys.argv[1])


def preview(made, path):
    names = {"screen": "Remote Desktop", "chat": "Chat", "voice": "Voice", "watch": "Watch Together",
             "playhost": "Play Together", "share": "Shared screen", "phone": "Phone screen", "shell": "Shell",
             "monitor": "Monitor", "tile": "Monitor tile", "addon": "Addon", "dsm": "Synology DSM",
             "usbpad": "USB controller", "folder": "Files folder", "xfer": "File transfer",
             "transfers": "Transfers", "media": "Media viewer", "dupes": "Duplicate copies",
             "usage": "Disk usage", "site": "Offline website", "clip": "Clipboard",
             "sharepick": "Share settings", "web": "Web page", "qbittorrent": "qBittorrent",
             "octoprint": "OctoPrint", "asus": "ASUS router", "pihole": "Pi-hole"}
    made = {"screen": Image.open(SRC / "assets/shortcut-256.png").convert("RGBA"), **made}
    cols, cw, ch = 7, 200, 210
    sheet = Image.new("RGB", (cols * cw, ((len(made) + cols - 1) // cols) * ch), "#3b4252")
    draw = ImageDraw.Draw(sheet)
    try:
        font = ImageFont.truetype("DejaVuSans.ttf", 17)
    except OSError:
        font = ImageFont.load_default()
    for i, key in enumerate(names):
        x, y = i % cols * cw, i // cols * ch
        big = made[key].resize((128, 128), Image.LANCZOS)
        sheet.paste(big, (x + 16, y + 20), big)
        small = made[key].resize((32, 32), Image.LANCZOS)
        sheet.paste(small, (x + 154, y + 100), small)
        draw.text((x + cw // 2, y + 176), names[key], font=font, fill="white", anchor="mm")
    sheet.save(path)


if __name__ == "__main__":
    main()
