// 从本人预检恢复批次，在事务外回读完整文件并按原请求恢复确认。
package directory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/roles"
)

// applyRun 只缓存事务外解析所需的文件和本次选择。
type applyRun struct {
	importRun
	in      *api.PersonnelImportConfirmRequest
	b       *ent.HcmPerBatch
	list    groupList
	chosen  []string
	command *ent.HcmCommand
	todo    groupList
	byKey   map[string]perfile.Group
	done    bool
}

// ImportConfirm 先按原命令判断是否已完成，命中时不重放任何业务动作。
func (s SelfAccess) ImportConfirm(ctx context.Context, in *api.PersonnelImportConfirmRequest) (*api.PersonnelImportGroupsReply, error) {
	if in.Batch == nil || !validKey(in.CommandId) {
		return nil, roles.ErrInvalid
	}
	a := &applyRun{in: in, importRun: importRun{id: in.Batch.ObjectId, request: in.Batch.RequestId}}
	if err := s.fileWork(ctx, a.id, false, a.load); err != nil {
		return nil, err
	}
	// 重放成功只回读受理结果。
	if !a.done {
		if err := a.confirm(ctx, s); err != nil {
			return nil, err
		}
	}
	return s.ImportGroups(ctx, in.Batch)
}

// load 回查命令只依赖当前会话、批次和完整请求。
func (a *applyRun) load(x *importSession) error {
	b, err := x.applyBatch(a.in.Batch)
	if err != nil {
		return err
	}
	if err = a.identify(x, b); err != nil || a.done {
		return err
	}
	// 办理范围来自受控的批次快照。
	a.b, a.batch, a.digest = b, b.ID, b.Digest
	if json.Unmarshal(b.Criteria, &a.cfg) != nil {
		return roles.ErrConflict
	}
	if err = a.check(x, b); err != nil {
		return err
	}
	a.list, err = x.groups(b)
	return err
}

// identify 命令与业务对象一起防重，原选择被篡改一律报冲突。
func (a *applyRun) identify(x *importSession, b *ent.HcmPerBatch) error {
	req := a.requestFor(x)
	saved, err := x.prior(req)
	if errors.Is(err, flow.ErrConflict) {
		return roles.ErrConflict
	}
	if err != nil {
		return err
	}
	a.command = saved
	// 同批仍有未选组时，新请求可继续提交，但旧请求绝不接手新选择。
	if saved != nil {
		a.done = b.State != "PROCESSING" || saved.ResultRef != cycle(b.ID, b.Version)
	} else if b.State != "WAITING" {
		return roles.ErrConflict
	}
	return nil
}

// cycle 批次版本与当前选组命令唯一对应。
func cycle(id, version int64) string { return fmt.Sprintf("%d-%d", id, version) }

// requestFor 命令摘要同时包含原命令、文件、选择和批次。
func (a *applyRun) requestFor(x *importSession) flow.Request {
	r := x.request("CONFIRM", a.in.CommandId, x.objectKey(), a.in)
	r.ActionCode = "PER_IMPORT_CONFIRM"
	return r
}

// check 一组一个提交事务，每次都核实资格、绑定、模板和源文件版本。
func (a *applyRun) check(x *importSession, b *ent.HcmPerBatch) error {
	if st, ok := x.access.matchStore(a.id, "entry"); !ok || st != x.store {
		return roles.ErrForbidden
	}
	ok, err := x.currentRule(b)
	if err != nil {
		return err
	}
	if !ok {
		return roles.ErrConflict
	}
	return a.source(x, b)
}

// confirm 选择内容和原始文件都在取得写锁之前解析。
func (a *applyRun) confirm(ctx context.Context, s SelfAccess) error {
	keys, err := a.list.selected(a.b, a.in.Selection)
	if err != nil {
		return err
	}
	a.chosen = keys
	rows, err := a.parseGroups()
	if err != nil {
		// 解析组数与预检结果必须完全一致。
		return err
	}
	if len(rows) == 0 || len(a.groups) != len(a.list) {
		return roles.ErrConflict
	}
	a.indexGroups()
	if err = s.fileWork(ctx, a.id, true, a.reserveGroups); err != nil || a.done {
		return err
	}
	return a.dispatch(ctx, s)
}

// indexGroups 只在本次确认期间建立内存索引。
func (a *applyRun) indexGroups() {
	a.byKey = map[string]perfile.Group{}
	for _, g := range a.groups {
		a.byKey[g.Key] = g
	}

}
