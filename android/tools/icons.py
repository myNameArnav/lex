"""Turns Lucide SVGs into Android vector drawables.

    npm pack lucide-static && tar xzf lucide-static-*.tgz
    uv run tools/icons.py package/icons play pause ...

A name ending in +fill is filled as well as outlined, and is saved as ic_<name>_fill.
"""
import re, sys, pathlib
import xml.etree.ElementTree as ET

src = pathlib.Path(sys.argv[1])
out = pathlib.Path(__file__).parent.parent / "core/src/main/res/drawable"

def n(v): return f"{float(v):g}"

def path(tag, a):
    g = lambda k, d="0": float(a.get(k, d))
    if tag == "path": return a["d"]
    if tag == "line": return f"M{a['x1']},{a['y1']}L{a['x2']},{a['y2']}"
    if tag in ("polyline", "polygon"):
        p = re.findall(r"-?[\d.]+", a["points"])
        d = "M" + "L".join(f"{p[i]},{p[i+1]}" for i in range(0, len(p), 2))
        return d + ("Z" if tag == "polygon" else "")
    if tag in ("circle", "ellipse"):
        cx, cy = g("cx"), g("cy")
        rx = g("r") if tag == "circle" else g("rx")
        ry = g("r") if tag == "circle" else g("ry")
        return f"M{n(cx-rx)},{n(cy)}a{n(rx)},{n(ry)} 0 1,0 {n(2*rx)},0a{n(rx)},{n(ry)} 0 1,0 {n(-2*rx)},0Z"
    if tag == "rect":
        x, y, w, h = g("x"), g("y"), g("width"), g("height")
        r = g("rx", a.get("ry", "0"))
        if r == 0: return f"M{n(x)},{n(y)}h{n(w)}v{n(h)}h{n(-w)}Z"
        c = lambda dx, dy: f"a{n(r)},{n(r)} 0 0,1 {n(dx)},{n(dy)}"
        return f"M{n(x+r)},{n(y)}h{n(w-2*r)}{c(r,r)}v{n(h-2*r)}{c(-r,r)}h{n(-(w-2*r))}{c(-r,-r)}v{n(-(h-2*r))}{c(r,-r)}Z"
    raise SystemExit(f"unknown shape {tag}")

for name in sys.argv[2:]:
    name, _, fill = name.partition("+")
    root = ET.parse(src / f"{name}.svg").getroot()
    body = ""
    for e in root:
        body += (f'    <path android:pathData="{path(e.tag.split("}")[1], e.attrib)}" android:strokeColor="#FFFFFFFF" '
                 'android:strokeWidth="2" android:strokeLineCap="round" android:strokeLineJoin="round"'
                 + (' android:fillColor="#FFFFFFFF"' if fill else "") + " />\n")
    file = out / f"ic_{name.replace('-', '_')}{'_fill' if fill else ''}.xml"
    file.write_text('<!-- Lucide, ISC licence: licenses/Lucide-ISC.txt -->\n'
        '<vector xmlns:android="http://schemas.android.com/apk/res/android" android:width="24dp" android:height="24dp" '
        f'android:viewportWidth="24" android:viewportHeight="24">\n{body}</vector>\n')
