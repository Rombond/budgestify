package money

import (
	"encoding/json"
	"errors"
)

// minorText accepts a JSON string or a JSON integer and keeps its digits as text.
type minorText string

func (n *minorText) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*n = minorText(s)
		return nil
	}
	var num json.Number
	if err := json.Unmarshal(b, &num); err != nil {
		return errors.New("amount: minor must be a string or an integer")
	}
	*n = minorText(num)
	return nil
}
