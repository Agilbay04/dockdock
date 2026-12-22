package docker

import (
	"fmt"
	"path/filepath"
)

// RemoteUnbound reports a project whose source is on the remote daemon host,
// not one associated with local files. It is a routing hint, not authority.
func RemoteUnbound(p ComposeProject) bool {
	return p.SourceScope == ComposeSourceServer || (p.remote && !p.localBound)
}

func SourceAvailability(p ComposeProject, index int) string {
	if p.SourceScope == ComposeSourceServer {
		return "Source is registered on the SSH server; open it through Remote Compose."
	}
	if p.remote && !p.localBound {
		return "Remote daemon paths are not local source authority. Attach existing local files; remote files are not copied."
	}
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
