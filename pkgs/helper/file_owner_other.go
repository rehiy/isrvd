//go:build !unix

package helper

import "os"

// PreserveFileOwner 在不支持 Unix 属主的平台上为空操作。
func PreserveFileOwner(_ *os.File, _ os.FileInfo) error {
	return nil
}
