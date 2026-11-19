package fx

import "context"

// Fake is a Source with canned observations, for tests (never the network).
type Fake struct {
	SourceName string
	Obs        []Observation
	Err        error
	Since      []string // the since argument of each Fetch
}

// Name implements Source.
func (f *Fake) Name() string { return f.SourceName }

// Fetch implements Source: the canned observations dated since or later.
func (f *Fake) Fetch(_ context.Context, since string) ([]Observation, error) {
	f.Since = append(f.Since, since)
	if f.Err != nil {
		return nil, f.Err
	}
	var out []Observation
	for _, o := range f.Obs {
		if o.Date >= since {
			out = append(out, o)
		}
	}
	return out, nil
}
