// 名单确认只在持有人员锁和核对资格的事务内解封原始文件，不对浏览器提供下载。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// OpeningOriginal 业务方持有经办人原命令与原件引用，清理中及其他用途不可用。
func (r SecretRepo) OpeningOriginal(ctx context.Context, tx *ent.Tx, u SecretUse, ref SecretRef) ([]byte, error) {
	if ref.Tenant != u.Tenant || ref.Item != "TEMP" || u.Case <= 0 || u.Command <= 0 {
		return nil, errSecret
	}
	q := SecretRead{Ref: ref, Book: u.Book, Scope: u.Scope}
	use, err := r.Uses.current(ctx, tx, q)
	if err != nil || !usable(use) || !u.sameOpening(use) {
		return nil, errSecret
	}
	// 只按稳定标识寻址，仍由资料仓储核对密文当前版及完整性。
	s, err := tx.HcmPerSecret.Get(ctx, ref.ID)
	if err != nil || s.CommandID == nil || *s.CommandID != u.Command || s.CaseID == nil || *s.CaseID != u.Case {
		return nil, errSecret
	}
	ref.Version = s.Version
	row, err := ref.lock(ctx, tx)
	if err != nil {
		return nil, errSecret
	}
	return r.Keys.verify(row)
}

// sameOpening 独立核对原件对应相同主体、实际公司和原单。
func (u SecretUse) sameOpening(v *ent.HcmPerRetention) bool {
	return v.SubjectKey != nil && *v.SubjectKey == u.Subject && v.CompanyKey != nil && *v.CompanyKey == u.Company && v.CaseID != nil && *v.CaseID == u.Case
}
