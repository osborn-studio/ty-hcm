// 新版名册按实际工作和授权对象逐列核验，仅在同一次名册事务内使用。
package directory

import (
	"context"
	"maps"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/roles"
)

// DailyAssignment 统一身份、归根、门店叶子及授权范围均由服务器按原工作加载。
type DailyAssignment struct {
	Work    per.DailyWork  // 未裁剪的工作，不能直接显示
	Company string         // 核准公司键
	Org     int64          // 实际归属门店
	Request policy.Request // 同一目录读取的可信时点、对象和职责
	Grants  []policy.Grant // 当前授权及全部适用拒绝
}

// Project 按已核目录范围一次读取两级资料版，不能沿用上次的工作行。
func (b RosterBasis) Project(ctx context.Context, db *ent.Client, rows []DailyAssignment) (RosterBasis, error) {
	if len(rows) == 0 || b.Epoch == "" {
		return RosterBasis{}, roles.ErrForbidden
	}
	q := rows[0].Request
	companies := map[string]bool{}
	for _, r := range rows {
		if !r.sameRead(q) {
			return RosterBasis{}, roles.ErrForbidden
		}
		companies[r.Company] = true
	}
	// 汇总公司后一次加载当期门店设置，避免逐工作查库。
	versions, e := perstore.LoadFieldVersions(ctx, db, q.Tenant, slices.Collect(maps.Keys(companies)))
	if e != nil {
		return RosterBasis{}, e
	}
	b.observation, b.Works = q.Date, nil
	return b.restrict(rows, versions)
}

// sameRead 不能拼接两个账号、两次选账或两个不同观察日的授权。
func (r DailyAssignment) sameRead(q policy.Request) bool {
	a := r.Request
	return a.Tenant == q.Tenant && a.Member == q.Member && a.Book == q.Book && a.Actor == q.Actor && a.Date == q.Date && a.At.Equal(q.At) &&
		a.Date != "" && len(a.Objects) > 0 && r.Org > 0 && r.Company != "" && (a.Action == "handle" || a.Action == "storeView")
}

// restrict 只让可见工作参与回执与统计。两个授权版号都参与分页签名。
func (b RosterBasis) restrict(rows []DailyAssignment, versions perstore.FieldVersions) (RosterBasis, error) {
	var versionsUsed []string
	for _, r := range rows {
		version, ok := versions.Resolve(r.Company, r.Org)
		if !ok {
			continue
		}
		// 只有通过整行核权的工作才参与人数与快照计算。
		w, ok := r.visible(version.Matrix)
		if !ok {
			continue
		}
		b.Works = append(b.Works, w)
		versionsUsed = append(versionsUsed, orgDigest(r.Company, r.Org, version.Company, version.Store, r.Request.Action, w.ID))
	}
	if len(b.Works) == 0 {
		return RosterBasis{}, roles.ErrForbidden
	}
	slices.Sort(versionsUsed)
	b.Epoch = rosterSeal("daily-fields", b.Epoch, versionsUsed)
	return b, nil
}

// visible 只接名册与获准导出的列，姓名和正式工号同一授权。待入职没有正式工号。
func (r DailyAssignment) visible(m per.FieldMatrix) (per.DailyWork, bool) {
	r = r.entryReadState()
	a, q, w := per.FieldAccess{Subject: r.Work.Root}, r.Request, r.Work
	if !r.stage() {
		return per.DailyWork{}, false
	}
	q.Fields = map[string]string{"name": "read"}
	if w.Kind != "ENTRY" {
		q.Fields["staffNo"] = "read"
	}
	if !a.AllowsVersion(q, r.Grants, m) {
		return per.DailyWork{}, false
	}
	// 同一工作只保留获准的列，历史工号须有此工作当前工号权。
	w.Fields = r.columns(a, m)
	if _, ok := w.Fields["staffNo"]; !ok || w.Kind == "ENTRY" {
		w.History = nil
	} else {
		w.History = slices.Clone(w.History)
	}
	return w, true
}

// columns 每列独立核对当前职责和矩阵，不能把缺权的列补为空值。
func (r DailyAssignment) columns(a per.FieldAccess, m per.FieldMatrix) map[string]string {
	q, fields := r.Request, map[string]string{}
	for _, key := range []string{"name", "staffNo", "company", "department", "store", "position", "date", "relation", "status", "payGroup", "phone"} {
		q.Fields = map[string]string{key: "read"}
		if v, ok := r.Work.Fields[key]; ok && a.AllowsVersion(q, r.Grants, m) {
			fields[key] = v
		}
	}
	return fields
}

// stage 待入职只能向有效送审或待到岗授权取资料，已离职按末日切断在职资格。
func (r DailyAssignment) stage() bool {
	q, w := r.Request, r.Work
	if w.Kind == "ENTRY" {
		return w.Valid && w.Submitted && (q.State == "APPROVING" || q.State == "ARRIVAL" || q.State == "PENDING_ARRIVAL")
	}
	if w.LastDay != "" && w.LastDay < q.Date {
		return w.Confirmed && q.State == "EXIT"
	}
	return q.State == "ACTIVE"
}

// entryReadState 名册等待到岗的进度名在资料目录中对应 ARRIVAL。
// 只映射待到岗行及相同状态的授权，保留原拒绝项和其余状态。
func (r DailyAssignment) entryReadState() DailyAssignment {
	if r.Work.Kind != "ENTRY" || r.Request.State != "PENDING_ARRIVAL" {
		return r
	}
	r.Request.State = "ARRIVAL"
	r.Grants = slices.Clone(r.Grants)
	for i, g := range r.Grants {
		if !slices.Contains(g.State, "PENDING_ARRIVAL") {
			continue
		}
		// 同一授权可能在其他行继续使用，不能改动原片。
		states := slices.Clone(g.State)
		for n, key := range states {
			if key == "PENDING_ARRIVAL" {
				states[n] = "ARRIVAL"
			}
		}
		r.Grants[i].State = states
	}
	return r
}
