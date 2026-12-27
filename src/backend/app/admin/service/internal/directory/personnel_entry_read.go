// 读取和重试均要求原成员、原绑定、原人及当前核准来源一致。
package directory

import (
	"encoding/json"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	docket "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// entryRecord 当前修订及完整原始字段，不能直接向界面序列化。
type entryRecord struct {
	row  *ent.HcmRevision // 当前版本
	body entryPayload     // 服务端原始数据
}

// currentEntry 先按账套和原人限定对象，不能用版本错误暴露他人单据。
func (e *entrySession) currentEntry(id string) (entryRecord, error) {
	var out entryRecord
	n, err := per.RecordID(id)
	if err != nil || fmt.Sprint(n) != id {
		return out, roles.ErrInvalid
	}
	return e.readOwned(n)
}

// readOwned 只加载当前企业、账套及原人办理的单据。
func (e *entrySession) readOwned(n int64) (entryRecord, error) {
	var out entryRecord
	a := e.access.q
	row, err := e.Tx.HcmRevision.Query().Where(r.ID(n), r.TenantID(a.Tenant), r.BookID(a.Book), r.FormKey("entry"),
		r.FormVersion("1"), r.OwnerMemberID(a.Member), r.OwnerBindingID(e.owner.BindingID), r.SubjectKey(e.store)).Only(e.ctx)
	if ent.IsNotFound(err) {
		return out, roles.ErrNotFound
	}
	if err != nil {
		return out, err
	}
	// 只允许仍为当前修订的本人草稿。
	if json.Unmarshal(row.Payload, &out.body) != nil || out.body.Data == nil {
		return out, roles.ErrConflict
	}
	// 旧协议无经办代次，即使原人重新获权也不能续用已交接的材料链接。
	if err = e.checkLegacyOwner(row); err != nil {
		return out, err
	}
	out.row = row
	return out, e.checkCurrent(out)
}

// checkLegacyOwner 旧读、下载、编辑和同键回查都在同一事务中核对办理登记。
func (e *entrySession) checkLegacyOwner(r *ent.HcmRevision) error {
	changed, err := e.Tx.HcmPerDocket.Query().Where(docket.TenantID(r.TenantID), docket.BookID(r.BookID), docket.CaseID(r.CaseID),
		docket.Or(docket.OwnerEpochNEQ(1), docket.OwnerBindingIDNEQ(e.owner.BindingID), docket.OwnerMemberNEQ(int64(e.owner.MemberID)), docket.RevisionIDNEQ(r.ID))).Exist(e.ctx)
	// 隐藏无权原单，不能借冲突状态判断其存在。
	if changed {
		return roles.ErrNotFound
	}
	return err
}

// checkCurrent 原单不能跨企业、公司或来源版本复用。
func (e *entrySession) checkCurrent(d entryRecord) error {
	a, q, p := e.access.q, e.input, d.body
	if p.Owner != a.Actor || p.Store != e.store || p.Object != q.ObjectId || p.Key != q.SourceKey || p.Version != q.SourceVersion {
		return roles.ErrNotFound
	}
	if p.Digest != e.digest || p.Segment == "" {
		return roles.ErrConflict
	}
	// 对照当前有效的业务修订号。
	ok, err := e.Tx.HcmCase.Query().Where(c.TenantID(a.Tenant), c.BookID(a.Book), c.ID(d.row.CaseID), c.BusinessCode("PER"),
		c.CurrentNo(d.row.RevisionNo), c.CompanyKey(e.company)).Exist(e.ctx)
	if err != nil {
		return err
	}
	if !ok || d.row.ApprovalState != "DRAFT" && d.row.ApprovalState != "VOID" {
		return roles.ErrConflict
	}
	return nil
}

// readEntry 预览不创建受理、段号或名额。
func (e *entrySession) readEntry(id, action string) (*api.PersonnelDraftReply, error) {
	d, err := e.currentEntry(id)
	if err != nil {
		return nil, err
	}
	// 仅本人回读可持较旧版本，预览仍须基于当前版本。上传预检只验归属，实际写入再比对版本。
	if action == "REPLAY" || action == "CHECK" {
		return d.body.reply(d.row), nil
	}
	seen, err := per.RecordID(e.input.ExpectedVersion)
	if err != nil || fmt.Sprint(seen) != e.input.ExpectedVersion {
		return nil, roles.ErrInvalid
	}
	if e.input.RevisionNo != fmt.Sprint(d.row.RevisionNo) || seen > d.row.Version || action != "READ" && seen != d.row.Version {
		return nil, roles.ErrConflict
	}
	return d.body.reply(d.row), nil
}

// entryMissing 按字段标明缺件，不代表提交或生效核准。
func entryMissing(d *api.PersonnelDraftData) []string {
	var missing []string
	fields := d.ProtoReflect().Descriptor().Fields()
	for i := 0; i < fields.Len(); i++ {
		f := fields.Get(i)
		if f.JSONName() != "note" && f.JSONName() != "staffNo" && !d.ProtoReflect().Has(f) {
			missing = append(missing, f.JSONName())
		}
	}
	return append(missing, "material")
}
