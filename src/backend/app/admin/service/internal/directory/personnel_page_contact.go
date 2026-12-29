// 入职审批只取本单仍可读的姓名和手机号，不开放填写表。
package directory

import "go-wind-admin/app/admin/service/internal/data"

// approvalContact 读取当前签署版，逐项排除无权及已清除的资料。
func (p *EntryReviewPage) approvalContact(t *approvalTicket, store data.SecretRepo) error {
	d := t.pool.docket
	if d.Kind != "ENTRY" || t.body.Issued == nil {
		return nil
	}
	// 正式入职资料使用和核验页相同的受控查阅与留证。
	form, err := data.EntryFormForDocket(t.ctx, t.Tx, d, t.Now)
	if err != nil {
		return err
	}
	q := data.EntryUnsealQuery{Docket: d, Form: form, Fields: []string{"name", "phone", "identity.kind", "identity.number"}}
	// 只有本版实际留存的字段才进入查阅集合。
	for _, k := range q.Fields {
		if form.Content.Fields[k].Ref > 0 && t.contactAllowed(k) {
			q.Allowed = append(q.Allowed, k)
		}
	}
	return p.readContact(t, q, store)
}

// readContact 到期字段不尝试解封，查阅留证失败则不返回原文。
func (p *EntryReviewPage) readContact(t *approvalTicket, q data.EntryUnsealQuery, store data.SecretRepo) error {
	var err error
	if p.Page.Cleared, err = q.ExcludeCleared(t.ctx, t.Tx); err != nil {
		return err
	}
	// 只使用本次登录的账号和绑定。
	store.Session = t.Actor
	p.Values, err = (data.EntryUnseal{Store: store}).ReviewValues(t.ctx, t.Tx, q, t.me.BindingID)
	return err
}

// contactAllowed 按实际池行重验完整授权，委托双方必须同时覆盖该字段。
func (t *approvalTicket) contactAllowed(key string) bool {
	s := t.pool.chosen
	n := t.fixed.rule.Nodes[t.pool.task.StepNo-1]
	c := s.Candidate
	// 不借用同人另一来源的选读权限。
	for _, pair := range t.grantPairs(n, c) {
		if t.poolSource(n, c, pair).Basis != s.Basis {
			continue
		}
		// 本人必须能独立取得该字段。
		if !t.originalPermit(c.Assignee, n, pair[0].row, key) {
			return false
		}
		// 委托人不能转授自己无权查看的资料。
		return c.Delegation == nil || t.originalPermit(c.Principal, n, pair[1].row, key)
	}
	return false
}
