// 最后一份工作截止时结束本人旧登录，与停权同一事务。
package directory

import "go-wind-admin/app/admin/service/internal/data"

// endLastLogin 本人已没有在职工作就结束旧登录，有没有系统授权都一样。
func (v *termChange) endLastLogin() error {
	ids, err := data.EndedLogins(v.ctx, v.Tx, data.ProfileWorkQuery{Tenant: v.q.Tenant, Person: v.job.PersonID, At: v.Now})
	if err != nil {
		return err
	}
	// 没有任何授权来源时，停权阶段不会建立来源清单。
	x := v.access
	if x == nil {
		x = &exitSources{termChange: v}
	}
	users := map[int64]bool{}
	for _, id := range ids {
		// 撤授权时已经结束过的登录不再重复升代。
		if !x.ended[id] {
			users[id] = true
		}
	}
	if len(users) == 0 {
		return nil
	}
	return x.endSessions(users)
}
