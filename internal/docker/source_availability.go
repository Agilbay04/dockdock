package docker

import (
	"fmt"
	"path/filepath"
)

func SourceAvailability(p ComposeProject, index int) string {
	if index < 0 || index >= len(p.Files) {
		return "Source path unavailable: Docker supplied no files. Attach existing local files."
	}
	path := p.Files[index]
	root, _, err := openEditorRoot(path)
	if err != nil {
		return fmt.Sprintf("Source unavailable locally: %s — directory missing or symlink. Attach existing. Remote paths are not copied.", path)
	}
	defer root.Close()
	info, err := root.Lstat(filepath.Base(path))
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Sprintf("Source unavailable locally: %s — missing or not a regular file. Attach existing.", path)
	}
	return path + " — available locally. Preview is opt-in; raw text may contain secrets."
}
