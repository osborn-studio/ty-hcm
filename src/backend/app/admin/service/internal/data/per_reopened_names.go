// 退撤换稿和整单重开只在新修订上重新计算同名组。
package data

import (
	"context"
	"encoding/json"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ReopenedNames 采用本次真实操作人留证，派发回避另按原单经办链计算。
type ReopenedNames struct {
	Revision int64      // 新修订号
	Command  int64      // 换稿命令
	Actor    flow.Actor // 真实操作人
	At       time.Time  // 锁内时刻
}

// FreezeReopenedNames 必须重读刚挂接的表单和新用途，待本人填写的稿仍由本人提交时查重。
func (r SecretRepo) FreezeReopenedNames(ctx context.Context, tx *ent.Tx, in ReopenedNames) error {
	row, err := tx.HcmPerDocket.Query().Where(d.RevisionID(in.Revision), d.Kind("ENTRY")).Only(ctx)
	if err != nil {
		return err
	}
	if row.Stage != "VERIFY" && row.Stage != "RETURNED" {
		return nil
	}
	var content FormContent
	if json.Unmarshal(row.Form, &content) != nil {
		return roles.ErrConflict
	}
	// 旧登记没有材料修订，或尚无整对姓名证件时不生成空组。
	if content.Revision == 0 || content.Fields["name"].Ref <= 0 || content.Fields["identity.number"].Ref <= 0 {
		return nil
	}
	return r.SettleNames(ctx, tx, nameSubmit{Docket: row, Actor: in.Actor, Command: in.Command, At: in.At})
}
