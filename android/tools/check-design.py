"""Keeps the apps to the few sizes, corners, colours and icons in docs/design.md.

    python3 tools/check-design.py

Says where something else is used. A line that has to differ ends with a comment that has "design:" and the reason in it.
"""
import pathlib, re, sys

here = pathlib.Path(__file__).parent.parent
THEME = {"Theme.kt", "styles.xml"}
# Characters that draw as a picture, and on some devices as an emoji.
PICTURES = re.compile("[\u2039\u203a\u2190-\u21ff\u2300-\u23ff\u25a0-\u27bf\u2b00-\u2bff\U0001f000-\U0001faff]")
SIZE = re.compile(r"(?<![\w.])(\d+(?:\.\d+)?)\.dp\b|\bdp\((\d+)\)|\"(\d+)dp\"")
COLOUR = re.compile(r"Color\(0x|Color\.a?rgb\(|\"#[0-9A-Fa-f]{6,8}\"")
CORNER = re.compile(r"RoundedCornerShape\(\d|cornerRadius = [\w.]*dp\(|android:radius=\"\d")

def wrong(file, line):
    for m in SIZE.finditer(line):
        n = float(next(g for g in m.groups() if g))
        # Lines and rings are 1 to 3 thick. From 64 on it is the size of a thing, and no longer a distance.
        if n > 3 and n < 64 and n % 4: yield f"{n:g} dp is not a step of 4"
    if m := PICTURES.search(line): yield f"“{m[0]}” used as a picture: take an icon from core/src/main/res/drawable"
    if file.name in THEME: return
    if COLOUR.search(line): yield "a colour of its own: add it to the theme, or use one from there"
    if CORNER.search(line): yield "a corner of its own"

bad = 0
for part in ("app", "tv"):
    source = here / part / "src/main"
    for file in sorted([*source.rglob("*.kt"), *source.rglob("*.java"), *source.glob("res/layout/*.xml"), *source.glob("res/values/*.xml")]):
        for n, line in enumerate(file.read_text().splitlines(), 1):
            code = re.sub(r"^\s*(//|\*|/\*).*", "", line)
            if "design:" in line: continue
            for why in wrong(file, code):
                print(f"{file.relative_to(here)}:{n}: {why}")
                bad += 1
sys.exit(1 if bad else 0)
