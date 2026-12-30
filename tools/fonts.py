"""Generates the reduced fonts in fonts/. Arguments: a checkout of
github.com/google/fonts and a folder with NotoSansCJK-*.ttc.
Needs: pip install fonttools uharfbuzz

Arabic and Indic words need shaping, which the program does not do. For those
languages every month and day name becomes one ready-made glyph: months at
U+E001-E00C, days (Sunday first) at U+E011-E017."""
import glob, gzip, json, os, sys
import uharfbuzz as hb
from fontTools import subset
from fontTools.fontBuilder import FontBuilder
from fontTools.pens.boundsPen import BoundsPen
from fontTools.pens.transformPen import TransformPen
from fontTools.pens.ttGlyphPen import TTGlyphPen
from fontTools.pens.recordingPen import DecomposingRecordingPen
from fontTools.ttLib import TTFont
from fontTools.varLib import instancer

here = os.path.dirname(os.path.abspath(__file__))
out = os.path.join(here, "..", "fonts")
data = json.load(gzip.open(os.path.join(here, "..", "data", "calendar.json.gz")))["languages"]
google, cjk = sys.argv[1:3]
ascii_ = "".join(map(chr, range(32, 127)))


def instance(folder, weight):
    path = [p for p in glob.glob(f"{google}/ofl/{folder}/*.ttf") if "Italic" not in p][0]
    f = TTFont(path)
    return instancer.instantiateVariableFont(f, {a.axisTag: weight if a.axisTag == "wght" else a.defaultValue for a in f["fvar"].axes})


def reduce(f, text):
    o = subset.Options()
    o.layout_features, o.hinting, o.name_IDs = [], False, ["*"]
    s = subset.Subsetter(o)
    s.populate(text=text)
    s.subset(f)
    return f


latin = "".join(sorted(set(ascii_ + "".join("".join(data[c]["months"] + data[c]["days"]) for c in "en pl de es fr it pt tr vi uk ru".split()))))
for folder, name, medium, bold in (("nunito", "Nunito", 600, 800), ("bitter", "Bitter", 500, 700), ("oswald", "Oswald", 400, 600), ("caveat", "Caveat", 600, 700)):
    for tag, w in (("Medium", medium), ("Bold", bold)):
        f = reduce(instance(folder, w), latin)
        f.save(f"{out}/{name}-{tag}.ttf")
        missing = [c for c in latin if ord(c) not in f.getBestCmap()]
    print(name, os.path.getsize(f"{out}/{name}-Bold.ttf"), "missing:", "".join(missing))

DIGITS = {"ar": "٠١٢٣٤٥٦٧٨٩", "fa": "۰۱۲۳۴۵۶۷۸۹", "ur": "۰۱۲۳۴۵۶۷۸۹", "hi": "०१२३४५६७८९", "bn": "০১২৩৪৫৬৭৮৯"}
for code, folder in (("ar", "notosansarabic"), ("fa", "notosansarabic"), ("ur", "notosansarabic"), ("hi", "notosansdevanagari"), ("bn", "notosansbengali")):
    for tag, w in (("Medium", 500), ("Bold", 700)):
        src = instance(folder, w)
        tmp = "/tmp/_shape.ttf"
        src.save(tmp)
        font = hb.Font(hb.Face(hb.Blob.from_file_path(tmp)))
        gs, order = src.getGlyphSet(), src.getGlyphOrder()
        words = {0xE001 + i: m for i, m in enumerate(data[code]["months"])}
        words |= {0xE011 + i: d for i, d in enumerate(data[code]["days"])}
        words |= {0x30 + i: d for i, d in enumerate(DIGITS[code])}
        words[0x20] = " "
        glyphs, metrics, cmap = {".notdef": TTGlyphPen(None).glyph()}, {".notdef": (500, 0)}, {}
        for cp, text in words.items():
            buf = hb.Buffer()
            buf.add_str(text)
            buf.guess_segment_properties()
            if code == "ur":
                buf.language = "ur"
            hb.shape(font, buf)
            pen, x = TTGlyphPen(None), 0
            for info, pos in zip(buf.glyph_infos, buf.glyph_positions):
                assert info.codepoint != 0, (code, text)
                rec = DecomposingRecordingPen(gs)
                gs[order[info.codepoint]].draw(rec)
                rec.replay(TransformPen(pen, (1, 0, 0, 1, x + pos.x_offset, pos.y_offset)))
                x += pos.x_advance
            n = f"u{cp:04X}"
            glyphs[n], cmap[cp] = pen.glyph(), n
            metrics[n] = (x, 0)
        fb = FontBuilder(src["head"].unitsPerEm, isTTF=True)
        fb.setupGlyphOrder(list(glyphs))
        fb.setupCharacterMap(cmap)
        fb.setupGlyf(glyphs)
        fb.setupHorizontalMetrics({n: (a, fb.font["glyf"][n].xMin if hasattr(fb.font["glyf"][n], "xMin") else 0) for n, (a, _) in metrics.items()})
        fb.setupHorizontalHeader(ascent=src["hhea"].ascent, descent=src["hhea"].descent)
        fb.setupNameTable({"familyName": f"Calendar Words {code}", "styleName": tag, "copyright": src["name"].getDebugName(0) or "", "licenseDescription": "SIL Open Font License 1.1"})
        fb.setupOS2()
        fb.setupPost()
        fb.save(f"{out}/Words-{code}-{tag}.ttf")
    print(code, os.path.getsize(f"{out}/Words-{code}-Bold.ttf"))

for code, number in (("ja", 0), ("ko", 1), ("zh", 2)):
    for tag in ("Medium", "Bold"):
        f = reduce(TTFont(f"{cjk}/NotoSansCJK-{tag}.ttc", fontNumber=number), "年月日년월" + "".join(data[code]["days"]))
        f.save(f"{out}/Words-{code}-{tag}.otf")
    print(code, os.path.getsize(f"{out}/Words-{code}-Bold.otf"))
