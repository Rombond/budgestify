package config

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Every setting this package reads is in docs/configuration.md, so the next one cannot be forgotten.
func TestEverySettingIsDocumented(t *testing.T) {
	code, err := os.ReadFile("config.go")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := os.ReadFile("../../../docs/configuration.md")
	if err != nil {
		t.Fatal(err)
	}
	found := regexp.MustCompile(`getenv\("([A-Z_]+)"`).FindAllStringSubmatch(string(code), -1)
	if len(found) < 25 {
		t.Fatalf("only %d settings found in config.go", len(found))
	}
	for _, m := range found {
		if !strings.Contains(string(doc), "`"+m[1]+"`") {
			t.Errorf("%s is not in docs/configuration.md", m[1])
		}
	}
}
