//go:build !unix

package account

import "os"

func fileOwner(info os.FileInfo) (int, int, bool) { return 0, 0, false }
