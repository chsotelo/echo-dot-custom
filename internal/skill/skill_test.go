package skill

import (
	"strings"
	"testing"
)

func TestModel(t *testing.T) {
	b, err := Model("Mi Butaca")
	if err != nil || !strings.Contains(string(b), `"invocationName": "mi butaca"`) || !strings.Contains(string(b), "FreeIntent") {
		t.Errorf("%v\n%s", err, b)
	}
}
