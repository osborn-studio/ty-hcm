// 草稿保存和作废仅在服务端锁内按原版本条件更新。
package directory

import (
	"encoding/json"
	"errors"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// editEntry 在旧版原稿上应用获权字段，保留不在掩码内的内容。
func (e *entrySession) editEntry(action string) (*api.PersonnelDraftReply, error) {
	d, err := e.currentEntry(e.input.RevisionId)
	if err != nil {
		return nil, err
	}
	if e.input.RevisionNo != fmt.Sprint(d.row.RevisionNo) || e.input.ExpectedVersion != fmt.Sprint(d.row.Version) {
		return nil, roles.ErrConflict
	}
	// 已核原单及绑定后按父子顺序取锁。漏锁必须释放整组后重来。
	if err = checkPersonnelLock(data.LockPERDraft(e.ctx, e.Tx, d.row)); err != nil {
		return nil, err
	}
	if err = e.patchEntry(d.body.Data); err != nil {
		return nil, err
	}
	// 删除只保留校验旧命令所需的经办、门店和来源，去掉所有个人字段。
	if action == "VOID" {
		p := d.body
		d.body = entryPayload{Owner: p.Owner, Store: p.Store, Object: p.Object, Key: p.Key, Version: p.Version, Digest: p.Digest, Segment: p.Segment, Data: &api.PersonnelDraftData{}}
	}
	return e.persistEntry(d, action)
}

// persistEntry 比较原经办人、旧版及当前修订，失败时不回显原稿。
func (e *entrySession) persistEntry(d entryRecord, action string) (*api.PersonnelDraftReply, error) {
	// 原始身份必须取自持久化载荷，当前身份只从会话传入。
	data, err := json.Marshal(d.body)
	if err != nil {
		return nil, err
	}
	edit := perstore.DraftEdit{Actor: e.owner, OwnerKey: d.body.Owner, Action: action, Number: d.row.RevisionNo, Version: d.row.Version, Payload: data, Now: e.Now}
	row, err := edit.Save(e.ctx, e.Tx.Client(), d.row)
	if err != nil {
		return nil, entryEditError(err)
	}
	// 禁止缺少更新结果时生成成功回执。
	if row == nil {
		return nil, roles.ErrConflict
	}
	return d.body.reply(row), nil
}

// entryEditError 只有已知业务失败转换为稳定状态，其他存储故障保留。
func entryEditError(err error) error {
	switch {
	case errors.Is(err, flow.ErrForbidden):
		return roles.ErrForbidden
	case errors.Is(err, flow.ErrInvalid):
		return roles.ErrInvalid
	case errors.Is(err, flow.ErrConflict), errors.Is(err, flow.ErrState):
		return roles.ErrConflict
	}
	return err
}
