"""Generates data/calendar.json.gz: names of months and days, country names and
official holidays. Needs: pip install holidays babel"""
import datetime, gzip, json, os, subprocess, sys

LANGUAGES = "en pl de es fr it pt tr vi uk ru ar fa ur hi bn zh ja ko".split()
YEARS = range(2025, 2041)
DAYS = {  # Sunday first; short enough for a narrow column
    "en": "Sun Mon Tue Wed Thu Fri Sat", "pl": "ndz pon wt śr czw pt sob",
    "ar": "أحد إثنين ثلاثاء أربعاء خميس جمعة سبت", "fa": "۱ش ۲ش ۳ش ۴ش ۵ش ج ش",
    "bn": "রবি সোম মঙ্গল বুধ বৃহ শুক্র শনি", "zh": "日 一 二 三 四 五 六", "vi": "CN T2 T3 T4 T5 T6 T7",
}


def names(code):
    from babel import Locale
    loc = Locale.parse(code)
    months = loc.months["stand-alone"]["wide"]
    short = loc.months["stand-alone"]["abbreviated"]
    week = loc.days["stand-alone"]["abbreviated"]
    clean = lambda s: s.replace(".", "").strip()
    if code in ("zh", "ja", "ko"):
        month_list = [str(i) for i in range(1, 13)]
    else:
        month_list = [months[i][0].upper() + months[i][1:] for i in range(1, 13)]
        if code == "bn":
            month_list[0], month_list[1] = "জানুয়ারি", "ফেব্রুয়ারি"
    short_list = [clean(short[i]) for i in range(1, 13)]
    if code == "ko":
        short_list = [f"{i}월" for i in range(1, 13)]
    if code == "vi":
        short_list = [f"Th{i}" for i in range(1, 13)]
    short_list = [s[0].upper() + s[1:] for s in short_list]
    days = DAYS[code].split() if code in DAYS else [clean(week[i]) for i in (6, 0, 1, 2, 3, 4, 5)]
    territories = {k: v for k, v in loc.territories.items() if len(k) == 2 and k.isalpha()}
    return {"months": month_list, "short": short_list, "days": days, "countries": territories}


def easter_julian(y):
    a, b, c = y % 4, y % 7, y % 19
    d = (19 * c + 15) % 30
    e = (2 * a + 4 * b - d + 34) % 7
    m, day = divmod(d + e + 114, 31)
    return datetime.date(y, m, day + 1) + datetime.timedelta(13)


def country_holidays(code):
    import holidays
    out = {}
    for y in YEARS:
        if code == "UA":  # the library lists none during martial law
            e = easter_julian(y)
            days = [datetime.date(y, m, d) for m, d in ((1, 1), (3, 8), (5, 1), (5, 8), (6, 28), (7, 15), (8, 24), (10, 1), (12, 25))]
            days += [e, e + datetime.timedelta(49)]
        else:
            days = [d for d in holidays.country_holidays(code, years=y) if d.year == y]
        if days:
            out[str(y)] = " ".join(sorted({d.strftime("%m%d") for d in days}))
    return out


if __name__ == "__main__":
    if len(sys.argv) == 3 and sys.argv[1] == "names":  # separate process: babel mixes up aliased data
        print(json.dumps(names(sys.argv[2]), ensure_ascii=False))
        sys.exit()
    import holidays
    lang = {c: json.loads(subprocess.check_output([sys.executable, __file__, "names", c])) for c in LANGUAGES}
    found = {}
    for c in sorted(holidays.list_supported_countries()):
        if len(c) == 2 and all(c in l["countries"] for l in lang.values()):
            h = country_holidays(c)
            if len(h) == len(YEARS):
                found[c] = h
    for l in lang.values():
        l["countries"] = {c: n for c, n in l["countries"].items() if c in found}
    data = json.dumps({"languages": lang, "holidays": found}, ensure_ascii=False, separators=(",", ":")).encode()
    path = os.path.join(os.path.dirname(__file__), "..", "data", "calendar.json.gz")
    with open(path, "wb") as f:
        f.write(gzip.compress(data, 9, mtime=0))
    print(len(found), "countries,", len(data), "->", os.path.getsize(path), "bytes")
    for c in LANGUAGES:
        print(c, lang[c]["months"][0], lang[c]["months"][11], lang[c]["short"][1], lang[c]["days"], lang[c]["countries"]["PL"])
