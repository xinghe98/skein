//go:build !windows

package daemon

import (
	"strings"

	"github.com/xinghe98/skein/pkg/protocol"
)

func platformProjectBrowseRoots() []protocol.ProjectBrowseRoot {
	return []protocol.ProjectBrowseRoot{
		{
			Label: "/",
			Path:  "/",
			Kind:  protocol.ProjectBrowseRootSystem,
		},
	}
}

func isBrowseDirHidden(_, name string) bool {
	return strings.HasPrefix(name, ".")
}
