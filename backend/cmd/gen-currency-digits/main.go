// Command gen-currency-digits writes the ISO 4217 minor-unit digits of internal/money as JSON, so the web app
// parses and formats amounts with the same digits as the server. Run by `make generate` (go generate).
package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/Rombond/budgestify/backend/internal/money"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: gen-currency-digits <out.json>")
		os.Exit(2)
	}
	b, err := json.MarshalIndent(money.AllDigits(), "", "\t") // map keys come out sorted
	if err == nil {
		err = os.WriteFile(os.Args[1], append(b, '\n'), 0o644)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
