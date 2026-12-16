package compat

import (
	"errors"
	"os"

	daemoncompat "IpacPanel/daemon/compat"
)

// RenameReplaceOrNew 在目标已存在时原子替换, 否则直接创建.
func RenameReplaceOrNew(src string, dst string, overwrite bool) error {
	if !overwrite {
		return RenameNoReplace(src, dst)
	}
	if err := daemoncompat.ReplaceFileAtomic(src, dst); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return RenameNoReplace(src, dst)
	}
	return nil
}
