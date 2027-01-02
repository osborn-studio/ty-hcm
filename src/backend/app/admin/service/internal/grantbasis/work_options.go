// 核准前列出受让人此刻可以作为依据的工作，与核准时的核对共用同一组事实和规则。
package grantbasis

import (
	"cmp"
	"context"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
)

// WorkAsk 一份申请的受让关联和原定生效时刻。
type WorkAsk struct {
	Binding int64  // 申请时的人员关联
	From    string // 预约生效时刻，空值表示即时
}

// WorkQuery 一次核对多份申请，企业和时刻对全部申请相同。
type WorkQuery struct {
	Tenant int64     // 企业
	At     time.Time // 事务内核定的时刻
	Asks   []WorkAsk // 按清单顺序排列的申请
}

// WorkOption 一份可以作为依据的工作，不含姓名、工号和入职日期。
type WorkOption struct {
	ID       int64  // 雇佣编号
	Employer string // 雇主编码，只用来换取公司名称
}

// Options 按申请顺序返回各自可用的工作，没有可用工作的申请对应空值。关联、档案、雇佣和截止各查一次。
func Options(ctx context.Context, tx *ent.Tx, q WorkQuery) ([][]WorkOption, error) {
	ids := make([]int64, len(q.Asks))
	for i, v := range q.Asks {
		ids[i] = v.Binding
	}
	owners, err := holders(ctx, tx, scope{q.Tenant, q.At}, ids)
	if err != nil {
		return nil, err
	}
	// 只读取这些人的档案、雇佣和截止，不扫描全企业。
	people := make([]int64, 0, len(owners))
	for _, v := range owners {
		people = append(people, v.person)
	}
	known, err := loadFacts(ctx, tx, q.Tenant, e.PersonIDIn(people...))
	if err != nil {
		return nil, err
	}
	// 以下只在内存中核对，不再查库。
	out := make([][]WorkOption, len(q.Asks))
	for i, v := range q.Asks {
		if o, ok := owners[v.Binding]; ok {
			out[i] = known.options(o.person, Grant{At: q.At, From: v.From})
		}
	}
	return out, nil
}

// options 只取本人的工作，并逐份套用核准时的规则。
func (f *facts) options(person int64, g Grant) []WorkOption {
	var out []WorkOption
	for id, j := range f.jobs {
		if j.PersonID == person && f.supports(workSource{Grant: g, job: id}) {
			out = append(out, WorkOption{id, j.EmployerKey})
		}
	}
	// 固定按雇佣编号排列，重复读取时顺序不变。
	slices.SortFunc(out, func(a, b WorkOption) int { return cmp.Compare(a.ID, b.ID) })
	return out
}
