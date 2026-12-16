package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// FoldText is text without case nor accents, so "Électricité" is found with "electricite" in every database.
func FoldText(s string) string {
	out, _, err := transform.String(transform.Chain(norm.NFKD, runes.Remove(runes.In(unicode.Mn)), norm.NFKC), s)
	if err != nil {
		out = s
	}
	return strings.ToLower(out)
}

func searchText(t TransactionRow) string {
	return FoldText(strings.Join(append([]string{t.Description, t.Note, t.MerchantKey}, t.Tags...), "\n"))
}

// likeEscape escapes the wildcards of LIKE (with ESCAPE '\').
var likeEscape = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// searchCondition is the SQL and arguments of "every word of q is in the line", in its own text or the bank's wording;
// minor, when not nil, also accepts a line of that absolute amount.
func searchCondition(p, q string, minor *int64) (string, []any) {
	var parts []string
	var args []any
	for _, w := range strings.Fields(FoldText(q)) {
		like := `%` + likeEscape.Replace(w) + `%`
		parts = append(parts, `(`+p+`search_text LIKE ? ESCAPE '\' OR EXISTS (SELECT 1 FROM transaction_details sd WHERE sd.transaction_id = `+p+`id
			AND LOWER(sd.original_description) LIKE ? ESCAPE '\'))`)
		args = append(args, like, like)
	}
	if len(parts) == 0 {
		return `1 = 1`, nil
	}
	cond := strings.Join(parts, ` AND `)
	if minor != nil {
		cond = `(` + cond + `) OR ABS(` + p + `amount_minor) = ?`
		args = append(args, *minor)
	}
	return cond, args
}

// tagLike is the pattern that finds a tag in the JSON array of tags.
func tagLike(tag string) string {
	b, _ := json.Marshal(tag)
	return `%` + likeEscape.Replace(string(b)) + `%`
}

// fillSearchText writes the search text of the lines of before migration 040, a page at a time.
func (s *Store) fillSearchText(ctx context.Context) error {
	for {
		n := 0
		err := s.inTx(ctx, func(tx *sql.Tx) error {
			rows, err := Ledger{q: tx}.queryTx(ctx, `SELECT `+txCols+` FROM transactions WHERE search_text IS NULL LIMIT 1000`)
			if err != nil {
				return err
			}
			n = len(rows)
			for _, r := range rows {
				if _, err := tx.ExecContext(ctx, `UPDATE transactions SET search_text = ? WHERE id = ?`, searchText(r), r.ID); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil || n == 0 {
			return err
		}
	}
}

// Tags counts the tags of the Transactions matching f.
func (l Ledger) Tags(ctx context.Context, f TransactionFilter) (map[string]int, error) {
	where, args := f.where()
	rows, err := l.q.QueryContext(ctx, `SELECT tags FROM transactions WHERE tags <> '[]' AND `+where, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int{}
	for rows.Next() {
		var js string
		if err := rows.Scan(&js); err != nil {
			return nil, err
		}
		var tags []string
		if err := json.Unmarshal([]byte(js), &tags); err != nil {
			return nil, err
		}
		for _, t := range tags {
			out[t]++
		}
	}
	return out, rows.Err()
}
