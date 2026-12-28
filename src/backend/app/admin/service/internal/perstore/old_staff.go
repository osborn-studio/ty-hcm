// 已核来源只能否决冲突的旧号，不能替代上传的原册证明。
package perstore

import (
	"context"
	"fmt"
	"os"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/roles"
)

// OldStaffRecord 仅交叉核对核准来源实际具有的原公司、原号、姓名和观察日。
type OldStaffRecord struct {
	Company, Number, Name string          // 原公司、工号、当时姓名
	Period                orgfacts.Period // 原任职期间
}

// CheckOldStaff 一次装载有效的核准来源，目录未配置时不构造旧册。
func (q Lookup) CheckOldStaff(ctx context.Context, tx *ent.Tx, old OldStaffRecord) error {
	if os.Getenv("PLAT_PER_SOURCE_DIR") == "" {
		return nil
	}
	rows, err := tx.HcmPerPolicy.Query().Where(p.TenantID(q.Tenant), p.Kind("APPROVAL"), PolicyForUse(),
		p.ValidFromLTE(q.Day), p.Or(p.ValidUntilIsNil(), p.ValidUntilGT(q.Day))).ForShare().All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		var a approval
		if decode(row.Spec, &a) != nil || !digestText.MatchString(a.FileDigest) || row.ApprovalRef == "" {
			continue
		}
		raw, err := normalizedSpec(row.Spec)
		if err != nil || digest(raw) != row.Digest {
			return roles.ErrConflict
		}
		if err = q.compareOld(a, old); err != nil {
			return err
		}
	}
	return nil
}

// compareOld 缺少原册文件不作为核准依据，只有同公司同号才校对范围和经历。
func (q Lookup) compareOld(a approval, old OldStaffRecord) error {
	raw, err := readFile(a.FileDigest)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var e evidence
	if decode(raw, &e) != nil {
		return roles.ErrConflict
	}
	if e.OriginalCompany != old.Company || e.StaffNo != old.Number {
		return nil
	}
	if e.Name != old.Name || a.Store != q.Store || a.Book != fmt.Sprint(q.Book) || e.Observed < old.Period.From || e.Observed >= old.Period.Until {
		return roles.ErrConflict
	}
	return nil
}
