package storage

import (
	"os"
	"path/filepath"
)

// SkillsDir returns ~/.prettylama/skills, creating the drop-in folder so
// users can add skill files without setup. Project-local discovery never
// creates directories (see ui/skills.go).
func SkillsDir() (string, error) {
	dir, err := getDir()
	if err != nil {
		return "", err
	}
	p := filepath.Join(dir, "skills")
	// best-effort: discovery below tolerates a missing directory, so a
	// failed mkdir only costs the convenience
	_ = os.MkdirAll(p, 0755)
	return p, nil
}
