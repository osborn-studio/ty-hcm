// 正式离职的系统核查项目由服务器列出，HR 只能确认自己添加的交接。
package directory

import (
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// issueItems 每个系统来源缺结果时均保留待核，月份按最后工作日确定。
func (t *approvalTicket) issueItems(in *api.PersonnelExitIssue) error {
	p := t.body.Term
	for _, kind := range []string{"SCHEDULE", "LEAVE", "BALANCE", "EXPENSE", "DISPUTE", "SECONDMENT", "SETTLEMENT"} {
		key := orgDigest(t.body.Key, kind)
		p.Items = append(p.Items, perstore.ExitItem{Kind: kind, Owner: t.me.Person, Period: p.Last[:7], Item: key, Proof: key, State: "PENDING"})
	}
	// 自填事项按登记内顺序回溯密封正文，不接受外部回执。
	for n, item := range in.Handovers {
		if item == nil || item.Completed == nil || !orgText(item.Title) || !orgText(item.Note) || t.handoverMember(item.Owner) == 0 {
			return ErrInvalid
		}
		key := fmt.Sprintf("HR-%s-%d", t.body.Key, n+1)
		row := perstore.ExitItem{Kind: "CUSTOM", Owner: item.Owner, Period: p.Last[:7], Item: key, Proof: key, State: "PENDING"}
		if item.GetCompleted() {
			row.State, row.Receipt = "CONFIRMED", key
		}
		p.Items = append(p.Items, row)
	}
	return nil
}

// handoverMember 负责人须是当前账套内唯一有效的成员，不能指定不明或已离职账号。
func (t *approvalTicket) handoverMember(key string) int64 {
	var id int64
	for _, m := range t.team.Members {
		if m.Person == key && key != "" {
			if id != 0 {
				return 0
			}
			id = int64(m.MembershipID)
		}
	}
	return id
}
