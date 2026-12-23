"""The normalisation of a line before the model. backend/internal/categorise/text.go must do exactly the same: a change here
needs the same change there and a new model."""
import re
import unicodedata

FOLD = str.maketrans({"ł": "l", "ß": "ss", "ø": "o", "æ": "ae", "œ": "oe", "đ": "d", "ı": "i", "ς": "σ", "*": " "})
UNSPACED = re.compile(r"([\u3040-\u30ff\u3400-\u9fff])")  # kana and Chinese characters


def token(w):
    """A word with digits is a reference, a date, a card: dropped, unless enough of it is a name."""
    if not re.search(r"\d", w):
        return w
    if len(re.sub(r"[^a-z]", "", w)) > 3 or not w.isascii():
        return re.sub(r"\d", " ", w)
    return " "


def norm(s):
    s = unicodedata.normalize("NFKC", s).lower().translate(FOLD)
    s = "".join(c for c in unicodedata.normalize("NFD", s) if not unicodedata.combining(c))
    s = " ".join(token(w) for w in s.split())
    s = "".join(c if c.isalnum() or c == "&" else " " for c in s)
    # scripts without spaces: every character is a word, pairs of words do the rest
    return " ".join(UNSPACED.sub(r" \1 ", s).split())
