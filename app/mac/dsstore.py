#!/usr/bin/env python3
"""Writes the .DS_Store of the disk image: how the Finder shows its window.

  dsstore.py <file>      Crew.app on the left, the link to Applications on the right, nothing else in the window

The usual way is to arrange the window in the Finder by script; that needs a screen and a permission, which the build
machine does not have. The format is not documented by Apple; this writes the one form needed here, with the blocks
where the Finder itself puts them: one header, one tree with a single page.
"""
import plistlib
import struct
import sys

WINDOW = (540, 330)  # its content, in points
ICONS = {"Applications": (400, 150), "Crew.app": (140, 150)}  # the middle of each icon


def blob(b):
    return b"blob" + struct.pack(">I", len(b)) + b


def plist(d):
    return blob(plistlib.dumps(d, fmt=plistlib.FMT_BINARY))


def record(name, code, value):
    return struct.pack(">I", len(name)) + name.encode("utf-16-be") + code + value


def records():
    # In the order the Finder looks them up: by name, then by code.
    yield record(".", b"bwsp", plist({
        "WindowBounds": "{{200, 200}, {%d, %d}}" % WINDOW,
        "ShowSidebar": False, "ContainerShowSidebar": False, "ShowToolbar": False, "ShowTabView": False,
        "ShowStatusBar": False, "ShowPathbar": False, "PreviewPaneVisibility": False, "SidebarWidth": 0,
    }))
    yield record(".", b"icvl", b"type" + b"icnv")
    yield record(".", b"icvp", plist({
        "viewOptionsVersion": 1, "arrangeBy": "none", "iconSize": 112.0, "textSize": 13.0, "labelOnBottom": True,
        "showIconPreview": True, "showItemInfo": False, "gridSpacing": 100.0, "gridOffsetX": 0.0, "gridOffsetY": 0.0,
        "scrollPositionX": 0.0, "scrollPositionY": 0.0,
        # The Finder's own background, light or dark: on another one the names can be unreadable.
        "backgroundType": 0, "backgroundColorRed": 1.0, "backgroundColorGreen": 1.0, "backgroundColorBlue": 1.0,
    }))
    yield record(".", b"vSrn", b"long" + struct.pack(">I", 1))
    for name, (x, y) in sorted(ICONS.items()):
        yield record(name, b"Iloc", blob(struct.pack(">IIII", x, y, 0xFFFFFFFF, 0xFFFF0000)))


def dsstore():
    recs = list(records())
    page = struct.pack(">II", 0, len(recs)) + b"".join(recs)
    if len(page) > 2048:
        raise SystemExit("dsstore.py: more than one page")
    tree = struct.pack(">IIIII", 2, 0, len(recs), 1, 0x1000)

    # Offsets count from byte 4. A block's address holds its size too: the lowest five bits are the power of two.
    blocks = [0x1800 | 11, 0x40 | 5, 0x1000 | 11]  # this table, the tree, the page
    free = {5: [32, 96], 7: [128], 8: [256], 9: [512], 10: [1024], 11: [2048]}
    free.update({n: [1 << n] for n in range(13, 31)})
    table = struct.pack(">II", len(blocks), 0) + struct.pack(">256I", *blocks, *[0] * (256 - len(blocks)))
    table += struct.pack(">I", 1) + b"\x04DSDB" + struct.pack(">I", 1)
    for n in range(32):
        table += struct.pack(">I", len(free.get(n, []))) + b"".join(struct.pack(">I", o) for o in free.get(n, []))

    out = bytearray(4 + 0x2000)
    out[0:20] = struct.pack(">I4sIII", 1, b"Bud1", 0x1800, 2048, 0x1800)
    for off, data in ((0x40, tree), (0x1000, page), (0x1800, table)):
        out[4 + off:4 + off + len(data)] = data
    return bytes(out)


if __name__ == "__main__":
    with open(sys.argv[1], "wb") as f:
        f.write(dsstore())
