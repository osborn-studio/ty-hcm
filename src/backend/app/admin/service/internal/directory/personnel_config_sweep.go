// 暂存清理作业接到现有的配置命令和备齐检查上，不另开入口。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// linkPolicy 编号规则接号段，暂存清理接作业，其余规则没有后续记录。
func (x *workSession) linkPolicy(v *ent.HcmPerPolicy, cmd *ent.HcmCommand, d *perstore.PolicyDecision) error {
	if v.Kind != "APPROVAL" {
		return x.staffPublication(v, cmd, d)
	}
	q := data.SweepPublication{Policy: v, Command: cmd, Member: int64(x.me.MembershipID), Now: x.Now}
	return seatError(q.Link(x.ctx, x.Tx))
}

// sweepReadiness 在原有检查上加一项。作业全企业共用，没登记时每家公司都列出。
func (x *workSession) sweepReadiness(r personnelRead, q ConfigReadinessQuery) (*ConfigReadiness, error) {
	// 用清理任务自己的判断。先查它，查询出错时后面的检查会一起失败，不会误报成没登记。
	_, lost := data.RegisteredSweep(x.ctx, x.Tx, r.q.Tenant)
	out, err := x.readiness(r, q)
	if err != nil || lost == nil {
		return out, err
	}
	item := MissingConfig{Code: "UPLOAD_SWEEP", Label: "上传暂存清理作业", Detail: data.SweepPolicyKey(r.q.Tenant), Required: true}
	for i := range out.Companies {
		c := &out.Companies[i]
		c.Ready, c.Missing = false, append(c.Missing, item)
	}
	out.Ready = false
	return out, nil
}
