// 同一企业用户申请在确认前按身份、选择代次及实际影响核准。
package roles

import "go-wind-admin/app/admin/service/internal/data/ent"

// Editor 保留外层已获权的事务，不开放独立提交。
type Editor struct {
	Actor           Actor   // 当前管理人
	Tx              *ent.Tx // 资料、身份、分配和事件共享事务
	AccountSnapshot         // 核验时刻与企业版本
	Digest          string  // 确认申请摘要
}

// ReviewEditor 与角色模板分区保存十分钟的申请核准摘要。
func (s *Store) ReviewEditor(a Actor, digest string, write bool) error {
	return s.reviewShared(a, "USER_EDITOR", digest, write)
}
