# The description model

Builds `backend/internal/categorise/model.ftz` (ADR 0022). Not needed to run or build Budgestify.

```sh
python -m venv .venv && . .venv/bin/activate && pip install duckdb
git clone https://github.com/facebookresearch/fastText && make -C fastText   # MIT
mkdir data && python fetch.py data        # names and categories of Overture Maps places, about 1 GB
sh train.sh data fastText/fasttext        # 3 minutes on 20 cores
cd ../../backend && go test ./internal/categorise
```

- `labels.py`: Overture categories → default categories and suggested subcategories. A new label also needs `subCategories`
  or `defaultCategories` in `backend/internal/ledger/categories.go`, and its name in `locales/`.
- `phrases.py`: banking vocabulary (salary, fees, cash machines...). A language is missing? Add its words here.
- `text.py`: the normalisation, the same as `backend/internal/categorise/text.go`.
- `testset.tsv`: invented lines of 20 countries, never used in training. No line of a real person belongs here.

Data: Overture Maps Foundation, places theme (CDLA-Permissive-2.0, Apache-2.0, CC0 by source).
