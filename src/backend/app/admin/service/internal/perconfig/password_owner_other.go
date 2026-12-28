//go:build !unix

// 无法核验普通文件属主的平台只接受管道。
package perconfig

import "os"

// passwordFileOwner 无法确认属主时拒绝文件输入。
func passwordFileOwner(_ os.FileInfo) bool {
	return false
}
