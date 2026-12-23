package categorise

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

// The model (ADR 0022) is a small text classifier in the quantised format of fastText (.ftz), trained by
// tools/categoriser on the names of Overture Maps places and on banking vocabulary. It runs here in plain Go: one
// line takes some microseconds, nothing leaves the server.

//go:embed model.ftz
var modelFile []byte

// Guess is what the model reads in a description. Label is a seeded category key, or LabelTransfer. Sub is the
// subcategory it could go to ("restaurants/cafe"), "" when unsure. Probabilities are 0 to 1.
type Guess struct {
	Label, Sub string
	P, SubP    float64
}

// confidence is the guess on the scale of the suggestions: below two past choices of the User (67), whatever the model says.
func (g Guess) confidence() int { return int(math.Round(g.P * 65)) }

// LabelTransfer is the label of a move of money between people or Accounts: never a category.
const LabelTransfer = "transfer"

// How sure the model must be (measured in tools/categoriser: 9 guesses in 10 are right from SureGuess).
const (
	MinGuess  = 0.4 // to be better than nothing
	SureGuess = 0.6 // to be preferred to the Connector's category
	SureSub   = 0.6 // to go down to the subcategory
	// refundGuess is for money in that the Connector says nothing of: a refund, when it surely comes from a shop.
	refundGuess = 0.8
)

var loadModel = sync.OnceValues(func() (*model, error) { return readModel(modelFile) })

// Read is the model's guess for the text of a line, the zero Guess when the text has no word it can use.
func Read(text string) Guess {
	m, err := loadModel()
	if err != nil { // the file is part of the binary: a test reads it
		return Guess{}
	}
	probs := m.predict(normalise(text))
	if probs == nil {
		return Guess{}
	}
	sums := make(map[string]float64, len(probs))
	for i, p := range probs {
		label, _, _ := strings.Cut(m.labels[i], "/")
		sums[label] += p
	}
	var g Guess
	for i, l := range m.labels {
		label, _, _ := strings.Cut(l, "/")
		if sums[label] > g.P {
			g = Guess{Label: label, P: sums[label]}
		}
		if label == g.Label && l != label && probs[i] > g.SubP {
			g.Sub, g.SubP = l, probs[i]
		}
	}
	return g
}

const (
	ftMagic   = 793712314
	ftVersion = 12
	ftSup     = 3 // model_name::sup
	ftSoftmax = 3 // loss_name::softmax
	endOfLine = "</s>"
)

type model struct {
	dim, buckets, minn, maxn, ngrams int
	words                            map[string]int32
	labels                           []string
	kept                             [][2]int32 // hashed n-grams that survived the pruning → row, sorted
	codes, normCodes                 []byte
	centroids, norms                 []float32
	subs, subDim                     int
	output                           []float32 // labels × dim
}

type modelReader struct {
	r   *bytes.Reader
	err error
}

func (r *modelReader) read(v any) {
	if r.err == nil {
		r.err = binary.Read(r.r, binary.LittleEndian, v)
	}
}

func (r *modelReader) i32() int {
	var v int32
	r.read(&v)
	return int(v)
}

func (r *modelReader) i64() int {
	var v int64
	r.read(&v)
	return int(v)
}

func (r *modelReader) flag() bool {
	var v uint8
	r.read(&v)
	return v != 0
}

// size is a count of the file, refused when more elements than the file has bytes.
func (r *modelReader) size(n int) int {
	if n < 0 || n > r.r.Len() {
		r.err = errors.Join(r.err, fmt.Errorf("model: bad size %d", n))
		return 0
	}
	return n
}

func (r *modelReader) floats(n int) []float32 {
	out := make([]float32, r.size(n))
	r.read(out)
	return out
}

func (r *modelReader) codes(n int) []byte {
	out := make([]byte, r.size(n))
	r.read(out)
	return out
}

func readModel(file []byte) (*model, error) {
	r := &modelReader{r: bytes.NewReader(file)}
	if magic, version := r.i32(), r.i32(); magic != ftMagic || version != ftVersion {
		return nil, errors.New("model: not a fastText file")
	}
	var args [12]int32
	r.read(&args)
	r.i64() // sampling threshold
	m := &model{dim: int(args[0]), ngrams: int(args[5]), buckets: int(args[8]), minn: int(args[9]), maxn: int(args[10]), words: map[string]int32{}}
	if args[6] != ftSoftmax || args[7] != ftSup || m.dim < 1 || m.buckets < 1 {
		return nil, errors.New("model: not a softmax classifier")
	}
	entries := r.i32()
	r.i32() // words
	r.i32() // labels
	r.i64() // tokens
	pruned := r.i64()
	for range r.size(entries) {
		var word []byte
		for r.err == nil {
			c, err := r.r.ReadByte()
			if r.err = err; err != nil || c == 0 {
				break
			}
			word = append(word, c)
		}
		r.i64() // count
		if r.flag() {
			m.labels = append(m.labels, strings.TrimPrefix(string(word), "__label__"))
		} else {
			m.words[string(word)] = int32(len(m.words))
		}
	}
	m.kept = make([][2]int32, r.size(pruned))
	r.read(m.kept)
	slices.SortFunc(m.kept, func(a, b [2]int32) int { return int(a[0]) - int(b[0]) })
	if !r.flag() {
		return nil, errors.New("model: not quantised")
	}
	qnorm := r.flag()
	rows, cols := r.i64(), r.i64()
	m.codes = r.codes(r.i32())
	r.i32() // dim
	m.subs, m.subDim = r.i32(), r.i32()
	last := r.i32()
	m.centroids = r.floats(m.dim * 256)
	if qnorm {
		m.normCodes = r.codes(rows)
		for range 4 {
			r.i32()
		}
		m.norms = r.floats(256)
	}
	if r.flag() {
		return nil, errors.New("model: quantised output is not supported")
	}
	labels, outCols := r.i64(), r.i64()
	m.output = r.floats(labels * outCols)
	if r.err != nil {
		return nil, r.err
	}
	if cols != m.dim || outCols != m.dim || labels != len(m.labels) || last != m.subDim || m.subs*m.subDim != m.dim ||
		len(m.codes) != rows*m.subs || !qnorm || rows < len(m.words)+len(m.kept) {
		return nil, errors.New("model: sizes that do not fit")
	}
	return m, nil
}

// ftHash is fastText's FNV-1a, which sign-extends each byte.
func ftHash(s string) uint32 {
	h := uint32(2166136261)
	for i := range len(s) {
		h = (h ^ uint32(int32(int8(s[i])))) * 16777619
	}
	return h
}

// predict is the probability of each label for a normalised text, nil when no part of it is known.
func (m *model) predict(text string) []float64 {
	if text == "" {
		return nil
	}
	hidden := make([]float32, m.dim)
	n := 0
	row := func(i int) {
		norm := m.norms[m.normCodes[i]]
		for s, code := range m.codes[i*m.subs : (i+1)*m.subs] {
			c := m.centroids[(s*256+int(code))*m.subDim:]
			for d := range m.subDim {
				hidden[s*m.subDim+d] += norm * c[d]
			}
		}
		n++
	}
	hashed := func(h int32) {
		if i, ok := slices.BinarySearchFunc(m.kept, h, func(k [2]int32, h int32) int { return int(k[0]) - int(h) }); ok {
			row(len(m.words) + int(m.kept[i][1]))
		}
	}
	tokens := append(strings.Fields(text), endOfLine)
	known := false
	hashes := make([]int32, len(tokens))
	for i, w := range tokens {
		hashes[i] = int32(ftHash(w)) //nolint:gosec // the wrap is the format's
		if id, ok := m.words[w]; ok {
			row(int(id))
			known = known || w != endOfLine
		}
		if w != endOfLine {
			before := n
			m.subwords("<"+w+">", hashed)
			known = known || n > before
		}
	}
	for i := range hashes {
		h := uint64(int64(hashes[i])) //nolint:gosec // the wrap is the format's
		for j := i + 1; j < len(hashes) && j < i+m.ngrams; j++ {
			h = h*116049371 + uint64(int64(hashes[j])) //nolint:gosec // the wrap is the format's
			hashed(int32(h % uint64(m.buckets)))       //nolint:gosec // below buckets
		}
	}
	if !known {
		return nil
	}
	scores := make([]float64, len(m.labels))
	top := math.Inf(-1)
	for l := range scores {
		var s float32
		for d, w := range m.output[l*m.dim : (l+1)*m.dim] {
			s += w * hidden[d] / float32(n)
		}
		scores[l] = float64(s)
		top = max(top, scores[l])
	}
	sum := 0.0
	for l, s := range scores {
		scores[l] = math.Exp(s - top)
		sum += scores[l]
	}
	for l := range scores {
		scores[l] /= sum
	}
	return scores
}

// subwords calls f with the bucket of each run of minn to maxn characters of w.
func (m *model) subwords(w string, f func(int32)) {
	for i := range w {
		j := i
		for n := 1; n <= m.maxn && j < len(w); n++ {
			_, size := utf8.DecodeRuneInString(w[j:])
			j += size
			if n >= m.minn && (n > 1 || i > 0 && j < len(w)) {
				f(int32(ftHash(w[i:j]) % uint32(m.buckets))) //nolint:gosec // below buckets
			}
		}
	}
}
