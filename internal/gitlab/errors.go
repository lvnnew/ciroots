package gitlab

import (
	"fmt"

	"github.com/lvnnew/ciroots/internal/resolve"
)

// EncodeRepoFilePath encodes a file path for GitLab's files API (no leading /).
func EncodeRepoFilePath(p string) string {
	return resolve.EncodeFilePath(p)
}

func notFoundErr(project, file, ref, msg string) error {
	return resolve.ErrNotFound(fmt.Sprintf("%s:%s@%s: %s", project, file, ref, msg))
}

func forbiddenErr(project, file, msg string) error {
	return resolve.ErrForbidden(fmt.Sprintf("%s:%s: %s", project, file, msg))
}
