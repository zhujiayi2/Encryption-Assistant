#!/usr/bin/env python3
"""Draws the Encryption Assistant icon and writes every size the packages use.

Needs Pillow. Run from the repository root:  python3 scripts/make-icons.py
The results are committed, so building a release does not need this script.
"""
import io
import struct
from pathlib import Path

from PIL import Image, ImageDraw

OUT = Path("packaging/icons")
SCALE = 4  # draw large, then shrink, for smooth edges
TOP, BOTTOM = (79, 142, 247), (29, 78, 216)  # the app's blue, light to dark
WINDOWS_MANIFEST = b"""<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <assemblyIdentity type="win32" name="EncryptionAssistant.Desktop" version="1.0.0.0"/>
  <dependency>
    <dependentAssembly>
      <assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/>
    </dependentAssembly>
  </dependency>
  <application xmlns="urn:schemas-microsoft-com:asm.v3">
    <windowsSettings>
      <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>
      <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2, PerMonitor</dpiAwareness>
    </windowsSettings>
  </application>
</assembly>
"""


def gradient(size):
    image = Image.new("RGBA", (size, size))
    draw = ImageDraw.Draw(image)
    for y in range(size):
        t = y / (size - 1)
        colour = tuple(round(a + (b - a) * t) for a, b in zip(TOP, BOTTOM))
        draw.line([(0, y), (size, y)], fill=colour + (255,))
    return image


def master(padding):
    """The icon at 1024 px. padding is the empty margin around the tile."""
    size = 1024 * SCALE
    s = lambda v: round(v * SCALE)
    image = Image.new("RGBA", (size, size), (0, 0, 0, 0))

    # Tile: a rounded square filled with the blue gradient.
    tile = s(1024 - 2 * padding)
    mask = Image.new("L", (size, size), 0)
    ImageDraw.Draw(mask).rounded_rectangle(
        [s(padding), s(padding), s(padding) + tile, s(padding) + tile], radius=round(tile * 0.225), fill=255)
    image.paste(gradient(size), (0, 0), mask)

    # Padlock, centred, drawn on a 1024 grid inside the tile.
    lock = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    draw = ImageDraw.Draw(lock)
    unit = (1024 - 2 * padding) / 1024
    c = lambda v: s(padding + v * unit)
    white = (255, 255, 255, 255)
    # Shackle: a thick upside-down U.
    thick = 72
    left, right, top, legs = 332, 692, 214, 470
    draw.arc([c(left), c(top), c(right), c(top + (right - left))], 180, 360, fill=white, width=c(thick) - c(0))
    half = (right - left) / 2
    draw.rectangle([c(left), c(top + half), c(left + thick), c(legs)], fill=white)
    draw.rectangle([c(right - thick), c(top + half), c(right), c(legs)], fill=white)
    # Body.
    draw.rounded_rectangle([c(262), c(440), c(762), c(812)], radius=c(70) - c(0), fill=white)
    # Keyhole, cut out in the dark blue.
    hole = BOTTOM + (255,)
    draw.ellipse([c(462), c(530), c(562), c(630)], fill=hole)
    draw.polygon([(c(487), c(600)), (c(537), c(600)), (c(552), c(722)), (c(472), c(722))], fill=hole)
    draw.rounded_rectangle([c(472), c(690), c(552), c(722)], radius=c(10) - c(0), fill=hole)

    # Soft shadow under the padlock.
    shadow = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    alpha = lock.getchannel("A").point(lambda a: a * 0.22)
    shadow.putalpha(alpha)
    shadow = shadow.transform(shadow.size, Image.AFFINE, (1, 0, 0, 0, 1, -s(14) * unit))
    from PIL import ImageFilter
    shadow = shadow.filter(ImageFilter.GaussianBlur(s(18) * unit))
    image.alpha_composite(Image.composite(shadow, Image.new("RGBA", (size, size)), mask))
    image.alpha_composite(lock)
    return image


def png(image, px):
    data = io.BytesIO()
    image.resize((px, px), Image.LANCZOS).save(data, "PNG", optimize=True)
    return data.getvalue()


def resource_object(machine, reloc_type, icons):
    """A COFF object with a .rsrc section holding icon group 1 and a DPI manifest.

    icons is a list of (size, png bytes). Resource data addresses are image
    relative, so each one gets an ADDR32NB relocation against the section.
    """
    ICON, GROUP, MANIFEST, LANG = 3, 14, 24, 0x0409
    group = struct.pack("<HHH", 0, 1, len(icons))
    for number, (px, data) in enumerate(icons, 1):
        group += struct.pack("<BBBBHHIH", px % 256, px % 256, 0, 0, 1, 32, len(data), number)
    leaves = [(ICON, number, data) for number, (_, data) in enumerate(icons, 1)]
    leaves.extend([(GROUP, 1, group), (MANIFEST, 1, WINDOWS_MANIFEST)])

    def directory(count):
        return struct.pack("<IIHHHH", 0, 0, 0, 0, 0, count)

    # Layout: root, one directory per type, one per name, then data entries,
    # then the data itself.
    types = sorted({kind for kind, _, _ in leaves})
    size_dir = lambda n: 16 + 8 * n
    offset = size_dir(len(types))
    type_at, name_at, lang_at = {}, {}, {}
    for kind in types:
        type_at[kind] = offset
        offset += size_dir(sum(1 for k, _, _ in leaves if k == kind))
    for kind, number, _ in leaves:
        name_at[(kind, number)] = offset
        offset += size_dir(1)
    for kind, number, _ in leaves:
        lang_at[(kind, number)] = offset
        offset += 16
    data_at = {}
    for kind, number, data in leaves:
        offset = (offset + 7) & ~7
        data_at[(kind, number)] = offset
        offset += len(data)
    section = bytearray(offset)

    section[0:16] = directory(len(types))
    for i, kind in enumerate(types):
        struct.pack_into("<II", section, 16 + 8 * i, kind, 0x80000000 | type_at[kind])
        names = [(k, n) for k, n, _ in leaves if k == kind]
        section[type_at[kind]:type_at[kind] + 16] = directory(len(names))
        for j, key in enumerate(names):
            struct.pack_into("<II", section, type_at[kind] + 16 + 8 * j, key[1], 0x80000000 | name_at[key])
    relocations = b""
    for kind, number, data in leaves:
        key = (kind, number)
        section[name_at[key]:name_at[key] + 16] = directory(1)
        struct.pack_into("<II", section, name_at[key] + 16, LANG, lang_at[key])
        struct.pack_into("<IIII", section, lang_at[key], data_at[key], len(data), 0, 0)
        relocations += struct.pack("<IIH", lang_at[key], 0, reloc_type)
        section[data_at[key]:data_at[key] + len(data)] = data

    count = len(relocations) // 10
    raw_at = 20 + 40
    reloc_at = raw_at + len(section)
    symbols_at = reloc_at + len(relocations)
    header = struct.pack("<HHIIIHH", machine, 1, 0, symbols_at, 1, 0, 0)
    section_header = struct.pack("<8sIIIIIIHHI", b".rsrc", 0, 0, len(section), raw_at, reloc_at, 0, count, 0, 0x40000040)
    symbol = struct.pack("<8sIhHBB", b".rsrc", 0, 1, 0, 3, 0)
    strings = struct.pack("<I", 4)
    return header + section_header + bytes(section) + relocations + symbol + strings


def main():
    OUT.mkdir(parents=True, exist_ok=True)
    flat = master(padding=40)   # Windows and Linux: nearly full size
    mac = master(padding=100)   # macOS: Apple's grid leaves a margin

    for px in (16, 24, 32, 48, 64, 128, 256, 512):
        (OUT / f"encryption-assistant-{px}.png").write_bytes(png(flat, px))
    (OUT / "encryption-assistant-1024.png").write_bytes(png(flat, 1024))
    # The Linux app sets its window icon from this copy.
    Path("internal/client/icon.png").write_bytes(png(flat, 128))

    # Windows .ico with PNG images inside.
    sizes = (16, 20, 24, 32, 36, 40, 45, 48, 54, 64, 72, 90, 108, 128, 256)
    images = [png(flat, px) for px in sizes]
    header = struct.pack("<HHH", 0, 1, len(images))
    offset = 6 + 16 * len(images)
    entries = b""
    for px, data in zip(sizes, images):
        entries += struct.pack("<BBBBHHII", px % 256, px % 256, 0, 0, 1, 32, len(data), offset)
        offset += len(data)
    (OUT / "encryption-assistant.ico").write_bytes(header + entries + b"".join(images))

    # Windows programs carry the icon as a resource. Go links any
    # rsrc_windows_<arch>.syso object in the main package into the program.
    for arch, machine, reloc in (("amd64", 0x8664, 3), ("arm64", 0xAA64, 2)):
        Path(f"rsrc_windows_{arch}.syso").write_bytes(resource_object(machine, reloc, list(zip(sizes, images))))

    # macOS .icns with PNG images inside.
    chunks = b""
    for kind, px in (("icp4", 16), ("icp5", 32), ("icp6", 64), ("ic07", 128), ("ic08", 256),
                     ("ic09", 512), ("ic10", 1024), ("ic11", 32), ("ic12", 64), ("ic13", 256), ("ic14", 512)):
        data = png(mac, px)
        chunks += kind.encode() + struct.pack(">I", len(data) + 8) + data
    (OUT / "AppIcon.icns").write_bytes(b"icns" + struct.pack(">I", len(chunks) + 8) + chunks)


if __name__ == "__main__":
    main()
