// 待核清单附带受让人可以作为依据的在职工作，只给雇佣编号和公司名称。
package allocation

import (
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/grantbasis"
)

// HoldJob 一份可以作为依据的在职工作。
type HoldJob struct {
	ID      int64  // 雇佣编号
	Company string // 公司名称，没有可显示的名称时为空
}

// attachJobs 整份清单的工作和公司名称各按批读取一次。
func (x *operation) attachJobs(rows []GrantHold) error {
	q := grantbasis.WorkQuery{Tenant: int64(x.actor.TenantID), At: x.now}
	for _, r := range rows {
		q.Asks = append(q.Asks, grantbasis.WorkAsk{Binding: r.Detail.Binding, From: startOf(r.Detail)})
	}
	options, err := grantbasis.Options(x.ctx, x.tx, q)
	if err != nil {
		return err
	}
	names, err := x.companyNames(options)
	if err != nil {
		return err
	}
	// 结果与清单等长同序。
	for i, list := range options {
		for _, v := range list {
			rows[i].Jobs = append(rows[i].Jobs, HoldJob{v.ID, names[v.Employer]})
		}
	}
	return nil
}

// startOf 预约时刻只取自原申请，缺失内容按即时处理。
func startOf(d grantbasis.HoldDetail) string {
	if d.Scope != nil {
		return d.Scope.From
	}
	return d.Direct.GetFrom()
}

// companyNames 按当天的正式组织名称换取公司名称，查不到的留空，不返回编码。
func (x *operation) companyNames(options [][]grantbasis.WorkOption) (map[string]string, error) {
	q := data.NameBatch{Tenant: x.actor.TenantID, Book: x.actor.BookID, Day: x.now.In(x.zone)}
	for _, list := range options {
		for _, v := range list {
			q.Rows = append(q.Rows, data.NameKeys{Company: v.Employer})
		}
	}
	// 没有任何可用工作时不需要名称。
	if len(q.Rows) == 0 {
		return nil, nil
	}
	names, err := data.LoadPersonnelNames(x.ctx, x.tx.Client(), q)
	if err != nil {
		return nil, err
	}
	// 名称缺失时不写入，由调用方按空名称返回。
	out := make(map[string]string, len(names))
	for i, v := range names {
		if v.Company != data.MissingName {
			out[q.Rows[i].Company] = v.Company
		}
	}
	return out, nil
}
