// 原号定位后只输出允许的补缺差额，不重写现职的任职、号主和有值字段。
package perstore

import (
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// OpeningWork 是当前在职事实，不从本次文件倒推。
type OpeningWork struct {
	Work int64          // 工作号
	Area per.ActionArea // 当前实际范围
	Pay  string         // 已有工资依据，空表示确实缺失
}

// indexWorks 当前在职按公司唯一，不能用无姓名或同公司多份工作自动认人。
func (g OpeningGroup) indexWorks() (map[string]OpeningWork, error) {
	result := make(map[string]OpeningWork)
	ids := map[int64]bool{}
	for _, v := range g.Active {
		if v.Work <= 0 || ids[v.Work] || result[v.Area.Company].Work != 0 || g.Profile.Name == "" {
			return nil, orgfacts.ErrConflict
		}
		result[v.Area.Company], ids[v.Work] = v, true
	}
	return result, nil
}

// applyRow 姓名与原号必须核对，其他共用值只许一致或补空。
func (p *OpeningPlan) applyRow(g OpeningGroup, r OpeningRow, w OpeningWork) error {
	if !staffKey(r.Number) || !g.Profile.agrees(r.Profile) || g.Rows[0].Profile != r.Profile {
		return orgfacts.ErrConflict
	}
	if err := g.original(r, w.Work > 0); err != nil {
		return err
	}
	// 已有工作只以原号补缺，不能从文件覆盖该工作任何非空项。
	if w.Work == 0 {
		return p.create(r)
	}
	if w.Area != r.Area || !compatibleValue(w.Pay, r.Pay) {
		return orgfacts.ErrConflict
	}
	if w.Pay == "" && r.Pay != "" {
		p.Pay[w.Work] = r.Pay
	}
	return nil
}

// original 复用 0030 的工作主号规则。号主表和标识表由仓储同事务再核。
func (g OpeningGroup) original(r OpeningRow, existing bool) error {
	q := StaffLookup{TenantID: g.Review.Tenant, Root: r.Person, Company: r.Area.Company, Complete: g.Complete, CanRead: true, History: g.History, Start: r.Enabled}
	for _, h := range g.History {
		if h.TenantID == q.TenantID && h.Company == q.Company && h.Number == r.Number && h.Root != r.Person {
			return orgfacts.ErrConflict
		}
	}
	// 在职看当前日有效主号，补录新工作则核清已离职的最近号和确认结果。
	no, err := "", error(nil)
	if existing {
		q.Start = g.Day
		no, err = q.NumberOnDay()
	} else {
		no, err = q.Resolve()
	}
	if err != nil || (existing || no != "") && no != r.Number {
		return orgfacts.ErrConflict
	}
	return nil
}

// compatibleValue 空白不是清除指令。
func compatibleValue(old, next string) bool { return old == "" || next == "" || old == next }

// agrees 身份按已核结果比对，不能把不同工资卡当补录。
func (p OpeningProfile) agrees(v OpeningProfile) bool {
	return v.Name != "" && (p.Name == "" || p.Name == v.Name) && compatibleValue(p.Phone, v.Phone) &&
		compatibleValue(p.Document, v.Document) && compatibleValue(p.Card, v.Card)
}

// additional 即使模板带了相同的卡号，也不追加一份现卡。
func (p OpeningProfile) additional(v OpeningProfile) OpeningProfile {
	if p.Name != "" {
		v.Name = ""
	}
	if p.Phone != "" {
		v.Phone = ""
	}
	// 证件与卡不随已有字段重建。
	if p.Document != "" {
		v.Document = ""
	}
	if p.Card != "" {
		v.Card = ""
	}
	return v
}

// MatchesOwner 预检只核对原号对应的姓名和证件，手机和卡仍在正式核对阶段复验。
func (p OpeningProfile) MatchesOwner(v OpeningProfile) bool {
	return p.agrees(OpeningProfile{Name: v.Name, Document: v.Document})
}
