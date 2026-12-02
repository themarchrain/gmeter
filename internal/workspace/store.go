package workspace

import (
	"encoding/json"
	"os"
)

// Load reads a workspace file. Legacy req.json files are imported as a single
// group with a single item.
func Load(path string) (*Workspace, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Normalize(data, NormalizeOptions{})
}

// Save writes the workspace as version 2 JSON.
func Save(path string, workspace *Workspace) error {
	data, err := json.MarshalIndent(workspace, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}
