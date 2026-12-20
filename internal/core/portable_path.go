package core

import "strings"

// PortablePath returns a path with forward slashes. Workers run shell
// commands, and a model that copies a Windows path with backslashes into one
// loses them, creating a stray file in the workspace; every Windows API
// accepts forward slashes.
func PortablePath(path string) string {
	return strings.ReplaceAll(path, `\`, "/")
}
