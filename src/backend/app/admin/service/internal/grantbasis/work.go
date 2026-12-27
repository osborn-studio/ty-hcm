// 只读取明确核准的工作，按实际办理账套的日历核查人员和截止。
package grantbasis

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	x "go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/orgclock"
)

// workSource 批次内流转的正面工作依据。
type workSource struct {
	Grant        // 原件与身份
	job   int64  // 雇佣主键
	proof string // 只保留可回查的批准引用
}

// writeWork 每项工作写一条不能复活的链接和相应的稳定来源键。
func (r *registration) writeWork(ctx context.Context) error {
	jobs, err := r.workFacts(ctx)
	if err != nil {
		return err
	}
	links := make([]*ent.HcmPerAccessLinkCreate, 0, len(r.work))
	// 整批核清才写入，未知或错误的工作不会变成待核。
	for _, w := range r.work {
		if !jobs.supports(w) {
			return ErrSource
		}
		links = append(links, r.tx.HcmPerAccessLink.Create().SetTenantID(w.Tenant).SetBookID(w.Book).
			SetEmploymentID(w.job).SetKind(w.Kind).SetGrantRowID(w.Row).SetCommandID(w.Command).SetProofRef(w.proof))
	}
	rows, err := r.tx.HcmPerAccessLink.CreateBulk(links...).Save(ctx)
	if err != nil {
		return err
	}
	return r.attach(rows)
}

// attach 以原件和工作定位，禁止用不同类别的同号授权替代。
func (r *registration) attach(rows []*ent.HcmPerAccessLink) error {
	type key struct {
		kind     string
		row, job int64
	}
	ids := map[key]int64{}
	for _, v := range rows {
		ids[key{v.Kind, v.GrantRowID, v.EmploymentID}] = v.ID
	}
	// 多份工作可在同一时刻开始，不能错开登记时刻规避唯一约束。
	for _, w := range r.work {
		id := ids[key{w.Kind, w.Row, w.job}]
		if id <= 0 {
			return ErrSource
		}
		source := fmt.Sprintf("%s.%d", w.Kind, w.job)
		r.bases = append(r.bases, w.basis(r.tx, "WORK", w.proof).SetSourceKey(source).SetAccessLinkID(id))
	}
	return nil
}

// workFacts 事务中一次取出同一受让人被逐项批准的工作。
func (r *registration) workFacts(ctx context.Context) (*facts, error) {
	g, tx := r.target, r.tx
	binding, err := tx.HcmPersonBinding.Query().Where(b.ID(g.Binding), b.PersonKey(g.Person), b.BoundAtLTE(g.At), b.EndedAtIsNil()).Exist(ctx)
	if err != nil || !binding {
		return nil, ErrSource
	}
	person, err := tx.HcmPerPerson.Query().Where(p.TenantID(g.Tenant), p.PersonKey(g.Person), p.CanonicalIDIsNil(), p.State("ACTIVE")).OnlyID(ctx)
	if err != nil {
		return nil, ErrSource
	}
	// 只用原件核准的编号筛选，账号没有自动认领的路径。
	ids := make([]int64, len(r.work))
	for i, v := range r.work {
		ids[i] = v.job
	}
	rows, err := tx.HcmPerEmployment.Query().Where(e.TenantID(g.Tenant), e.PersonID(person), e.IDIn(ids...)).All(ctx)
	if err != nil {
		return nil, err
	}
	return r.windows(ctx, ids, rows)
}

// facts 每个工作按自身原账套时区和当前未关闭的截止核实。
type facts struct {
	jobs  map[int64]*ent.HcmPerEmployment  // 绑定本人的已核工作
	zones map[int64]string                 // 用工归属账套日历
	cuts  map[int64]*ent.HcmPerExitCurrent // 离职实际截止
}

// windows 截止和账套都按集合加载，支持同一人跨公司用工。
func (r *registration) windows(ctx context.Context, ids []int64, rows []*ent.HcmPerEmployment) (*facts, error) {
	out := &facts{map[int64]*ent.HcmPerEmployment{}, map[int64]string{}, map[int64]*ent.HcmPerExitCurrent{}}
	bookIDs := make([]int64, len(rows))
	for i, j := range rows {
		out.jobs[j.ID] = j
		bookIDs[i] = j.OriginBookID
	}
	// 账套在同一企业内按真实工作归属加载。
	tenant := r.target.Tenant
	books, err := r.tx.HcmBook.Query().Where(hcmbook.TenantID(tenant), hcmbook.IDIn(bookIDs...)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, v := range books {
		out.zones[v.ID] = v.TimeZone
	}
	return r.exits(ctx, ids, out)
}

// exits 同一工作不能有两个生效中的离职截止。
func (r *registration) exits(ctx context.Context, ids []int64, out *facts) (*facts, error) {
	cuts, err := r.tx.HcmPerExitCurrent.Query().Where(x.TenantID(r.target.Tenant), x.EmploymentIDIn(ids...), x.ClosedAtIsNil()).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range cuts {
		if out.cuts[c.EmploymentID] != nil {
			return nil, ErrSource
		}
		out.cuts[c.EmploymentID] = c
	}
	return out, nil
}

// supports 生效日必须在真实的工作期间内。预约不按提交日认领工作。
func (f *facts) supports(w workSource) bool {
	j := f.jobs[w.job]
	if j == nil || strings.TrimSpace(j.RelationProof) == "" {
		return false
	}
	at := w.At
	if w.From != "" {
		stamp, err := time.Parse(time.RFC3339Nano, w.From)
		if err != nil {
			return false
		}
		if stamp.After(at) {
			at = stamp
		}
	}
	// 自然日期的结束日不含，最后工作日当天仍然在册。
	day, err := orgclock.Day(at, f.zones[j.OriginBookID])
	if err != nil || day < j.ValidFrom.Format(time.DateOnly) || j.ValidUntil != nil && day >= j.ValidUntil.Format(time.DateOnly) {
		return false
	}
	c := f.cuts[j.ID]
	return c == nil || day <= c.LastDay.Format(time.DateOnly) && c.CutAt != nil && at.Before(*c.CutAt)
}
