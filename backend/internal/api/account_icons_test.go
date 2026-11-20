package api

import (
	"slices"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/ledger"
)

// the icon list the ledger accepts and the AccountIcon enum of the spec must stay the same set
func TestAccountIconsMatchTheSpecEnum(t *testing.T) {
	spec, err := GetSwagger()
	if err != nil {
		t.Fatal(err)
	}
	var enum []string
	for _, v := range spec.Components.Schemas["AccountIcon"].Value.Enum {
		enum = append(enum, v.(string))
	}
	got := slices.Clone(ledger.AccountIcons)
	slices.Sort(got)
	slices.Sort(enum)
	if !slices.Equal(got, enum) {
		t.Errorf("ledger.AccountIcons = %v, spec enum = %v", got, enum)
	}
	for _, i := range ledger.AccountIcons {
		if !AccountIcon(i).Valid() {
			t.Errorf("%q is not a valid AccountIcon", i)
		}
	}
}
