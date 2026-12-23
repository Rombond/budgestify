# 0022 — A small model reads the descriptions

**Status:** accepted (2026-12-23). Amends 0016 (built-in knowledge) and 0021 (automatic sorting).

## Context
Built-in knowledge was a hand-written list of Canadian merchants. Budgestify is self-hosted anywhere: no list covers the
shops of every country, and a list only helps those who wrote it (it knew 9 % of invented lines from 20 countries). The
server is often a small machine shared with other services, so a language model is out of the question, and sending
descriptions to a service outside is too.

## Decision
A text classifier, in the quantised format of fastText, is embedded in the binary (`categorise/model.ftz`, 1.8 MB) and
read by plain Go (`categorise/model.go`, no cgo): about 10 µs a line, a few MB of memory, no network. It learns from the
names of 27 million places of Overture Maps in 250 countries and from banking vocabulary in some 25 languages
(`tools/categoriser`, reproducible in five minutes). `categorise/text.go` and `tools/categoriser/text.py` must stay identical.

**Order** (`categorise.Automatic`): the User's choice for the Merchant, the model from 0.6, the User's choices for the
Connector's category, the Connector's category, Merchants of the same name, the model from 0.4. The model never overrides a
User or a rule. It also recognises moves of money (`transfer`): that is never a category. Cash machines get the new default
category Cash, even when the Connector calls them transfers; Education is new too.

**Automatic categories are marked** in the lists. Saving the line, or confirming in one tap, makes the category the User's:
the mark goes, and later lines learn from it. (Before, only a different category did.)

**Suggested subcategories.** The model tells 30 finer kinds of spending apart (`restaurants/cafe`). When a category has 5
lines or more of one, "To categorise" proposes to create it and to move them there; the run can be undone, a refusal is
remembered per User (migration 051). It cannot invent a category outside this list.

## Measures (2026-12-23)
638 invented lines of 20 countries, never trained on (half of them guided the settings, `testset.tsv`): 78 % right, 16 % left alone, 93 % right among
those categorised. On a real Canadian household, without any history: 87 % right, against 76 % for the former list with
the bank's categories. A model 3 times larger gains 2 points. Weakest: short names of local shops, which only the
User's choices can teach.

## Sources
Overture Maps places, release 2026-12-16.0: CDLA-Permissive-2.0, Apache-2.0 and CC0 by source, no OpenStreetMap data.
fastText: MIT. The model holds no address and no text of any user.
