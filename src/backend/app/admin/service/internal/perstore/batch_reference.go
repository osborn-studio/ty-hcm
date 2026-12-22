// 已核准的文件引用只对同一主体、受理、版本及范围有效。
package perstore

import (
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"regexp"
)

// BatchReference 来自实际受控存储和审批快照，不接受客户端自行声明。
type BatchReference struct {
	Tenant, Book, Batch, File int64  // 企业、账套、批次与受控文件
	Snapshot                  int64  // 受理时刻版本，零可表示初始状态
	Version                   string // 存储版本
	Digest, Scope             string // 内容及范围摘要
}

// batchDigest 受理与取件时统一使用小写摘要。
var batchDigest = regexp.MustCompile("^[0-9a-f]{64}$")

// MatchBatchReference 授权失效或任何版本变化均要求重新受理。
func MatchBatchReference(approved, actual BatchReference) error {
	if approved != actual || approved.Tenant < 1 || approved.Tenant > 4294967295 || approved.Book < 1 || approved.Batch < 1 ||
		approved.File < 1 || approved.File > 4294967295 || approved.Snapshot < 0 || !per.TermReference(approved.Version) ||
		!batchDigest.MatchString(approved.Digest) || !batchDigest.MatchString(approved.Scope) {
		return roles.ErrConflict
	}
	return nil
}
