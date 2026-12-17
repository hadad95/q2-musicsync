package settings

import (
	"os"
	"strings"
	"testing"
)

// The README's examples must be ones the app accepts.
func TestReadme(t *testing.T) {
	text, err := os.ReadFile("../README.md")
	if err != nil {
		t.Fatal(err)
	}
	examples := strings.Split(string(text), "```ini\n")[1:]
	if len(examples) != 3 {
		t.Fatalf("%d examples", len(examples))
	}
	for _, e := range examples {
		e, _, _ = strings.Cut(e, "```")
		if !strings.Contains(e, "ADDRESS") {
			e = "ADDRESS = 1\n" + e
		}
		if _, err := read(t, e); err != nil {
			t.Errorf("%v in\n%s", err, e)
		}
	}
}
