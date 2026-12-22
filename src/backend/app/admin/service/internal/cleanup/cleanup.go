// Package cleanup 统一处理事务兜底回滚和文件关闭，不输出敏感内容。
package cleanup

import (
	"database/sql"
	"errors"
	"log"
	"runtime/debug"
)

// release 已提交或已回滚的事务无需再次清理。
func release(action func() error) error {
	err := action()
	if errors.Is(err, sql.ErrTxDone) {
		return nil
	}
	return err
}

// Finish 用于 defer。记录清理失败，保留原业务操作结果。
func Finish(action func() error) {
	if err := release(action); err != nil {
		log.Printf("PLAT_CLEANUP_FAILURE %T\n%s", err, debug.Stack())
	}
}
