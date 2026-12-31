package skill

import (
	"strings"
	"testing"
)

func TestModel(t *testing.T) {
	b, err := Model("Mi Sala")
	if err != nil || !strings.Contains(string(b), `"invocationName": "mi sala"`) || !strings.Contains(string(b), "FreeIntent") {
		t.Errorf("%v\n%s", err, b)
	}
}
