"""Writes DIR/train.txt and DIR/holdout.txt for fastText from the places of fetch.py and phrases.py: python prepare.py DIR"""
import math
import random
import sys

import duckdb

from labels import label
from phrases import FILL, NOISE, P
from text import norm

CAP = 260_000  # lines per label
PER_COUNTRY = 15_000  # most frequent names of a label in a country, so that no country drowns the others
PER_PHRASE = 900
PEOPLE = [norm(x) for x in """martin dupont|anna müller|john smith|maria garcia|li wei|rahul sharma|yuki tanaka|sofia rossi|jan de vries|ayse
 yilmaz|joao silva|erik svensson|kowalski anna|emma tremblay|nguyen van|ivan petrov|m mme bernard|mr brown|sra lopez|dr meier""".split("|")]


def main(d):
    random.seed(1)
    db = duckdb.connect()
    places = f"read_parquet('{d}/p*.parquet')"
    db.execute("create table m(b varchar, t varchar, l varchar)")
    pairs = [(b, t, label(b, t)) for b, t in db.execute(f"select distinct b, t from {places}").fetchall()]
    db.executemany("insert into m values (?, ?, ?)", [p for p in pairs if p[2]])
    towns = [norm(r[0]) for r in db.execute(f"""select name from {places} where b in ('train_station', 'geographic_entities', 'airport')
        and length(name) < 22 using sample 60000 rows""").fetchall()]
    rows = db.execute(f"""with x as (select name, cc, l, sum(n) n from {places} p join m on p.b = m.b and p.t is not distinct from m.t group by all),
        y as (select *, row_number() over (partition by l, cc order by n desc, hash(name)) k from x)
        select name, l, n, hash(name) % 50 = 0 from y where k <= {PER_COUNTRY}""").fetchall()
    random.shuffle(rows)
    noise, fill = [norm(x) for x in NOISE], [norm(x) for x in FILL]
    out, holdout, count = [], [], {}

    def dirty(s):  # a name as a statement shows it: cut, after the bank's words, before a town
        if random.random() < 0.15 and len(s) > 14:
            s = s[: random.randint(10, 22)]
        if random.random() < 0.35:
            s = random.choice(noise) + " " + s
        if random.random() < 0.4:
            s += " " + random.choice(towns)
        return s

    for name, l, n, held in rows:
        s = norm(name)
        if len(s) < 2:
            continue
        if held:
            holdout.append((l, s))
            continue
        for _ in range(min(6, 1 + int(math.log2(n)))):
            if count.get(l, 0) < CAP:
                count[l] = count.get(l, 0) + 1
                out.append((l, dirty(s)))
    names = [norm(r[0]) for r in random.sample(rows, 20_000)]
    for l, phrases in P.items():
        for p in phrases:
            for _ in range(PER_PHRASE):
                w = [norm(p)]
                if random.random() < 0.45:
                    w.append(random.choice(PEOPLE if random.random() < 0.5 else names))
                if random.random() < 0.35:
                    w.append(random.choice(fill))
                if random.random() < 0.25:
                    w.append(random.choice(fill))
                random.shuffle(w)
                if random.random() < 0.35:
                    w.insert(0, random.choice(noise))
                if random.random() < 0.3:
                    w.append(random.choice(towns))
                out.append((l, " ".join(w)))
                count[l] = count.get(l, 0) + 1
    random.shuffle(out)
    for f, lines in ("train", out), ("holdout", holdout[:200_000]):
        with open(f"{d}/{f}.txt", "w") as o:
            o.writelines(f"__label__{l} {s}\n" for l, s in lines)
    print(len(out), "lines,", len(count), "labels")


if __name__ == "__main__":
    main(sys.argv[1])
