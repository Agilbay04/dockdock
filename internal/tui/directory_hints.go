package tui

// Examples are display-only: never copy them into a form value or touch disk.
func composeDirectoryHint(goos string, create bool) string {
	example := "/home/alex/projects/demo-stack"
	switch goos {
	case "darwin":
		example = "/Users/alex/projects/demo-stack"
	case "windows":
		example = `C:\Users\alex\projects\demo-stack`
	}
	rule := "Existing directory/files; symlink parents rejected."
	if create {
		rule = "Parent must exist; target absent; written only on Save."
	}
	return "e.g. " + example + "\nLiteral full path; no ~/$HOME expansion; paste spaces.\n" + rule
}
