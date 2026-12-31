// Package skill holds the Alexa interaction model.
package skill

import (
	_ "embed"
	"encoding/json"
	"strings"
)

//go:embed es-US.json
var model []byte

// Model returns the interaction model, called by the given name.
func Model(name string) ([]byte, error) {
	var m map[string]any
	if err := json.Unmarshal(model, &m); err != nil {
		return nil, err
	}
	m["interactionModel"].(map[string]any)["languageModel"].(map[string]any)["invocationName"] = strings.ToLower(name)
	return json.MarshalIndent(m, "", "  ")
}
