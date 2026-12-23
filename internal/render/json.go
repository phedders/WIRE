package render

import (
	"encoding/json"

	"wire/internal/model"
)

// JSON renders the complete graph as pretty-printed JSON.
func JSON(g *model.Graph) ([]byte, error) {
	b, err := json.MarshalIndent(g, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}
