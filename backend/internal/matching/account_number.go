package matching

import (
	"regexp"
	"strings"
)

// namedAccount finds the account a bank names in a transfer's wording: "Transfer - Internet /to 023418 PCA",
// "Virement /de 023418".
var namedAccount = regexp.MustCompile(`(?i)(?:^|[\s/])(?:to|from|à|a|au|de|du|vers)\s+(\d{5,12})\b`)

// NamedAccount is the account number a transfer's description names as its other side, "" when it names none, or
// several.
func NamedAccount(description string) string {
	found := namedAccount.FindAllStringSubmatch(description, 2)
	if len(found) != 1 {
		return ""
	}
	return found[0][1]
}

// NumberFits reports whether an account number may be that of the bank account with these last digits. A bank gives
// either the end of the number itself, or that of the number with its check digit, which a transfer's wording leaves out
// (for example folio 023418, last digits 4183).
func NumberFits(number, mask string) bool {
	if len(mask) < 4 || len(number) < 4 {
		return false
	}
	return strings.HasSuffix(number, mask) || strings.HasSuffix(number, mask[:len(mask)-1])
}
