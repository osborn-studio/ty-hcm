// 代录照片上传在统一企业锁内核对当前经办、代录方式、页面版本和照片可写项。
package directory

import (
	"context"
	"crypto/rand"
	"fmt"
	"strings"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	hcmcommand "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ProxyUploadCommand 一次代录照片上传的页面版本、请求号、受控摘要和槽位。
type ProxyUploadCommand struct {
	Target   VerifyTarget // 页面版本
	Request  string       // 请求号
	Digest   string       // 槽位和文件指纹摘要
	Category string       // 照片槽位
	Replay   bool         // 合件响应重试只回读原归单
}

// ProxyUpload 锁内已核准的代录上传事实，资料仓储据此复核命令和槽位。
type ProxyUpload struct {
	Target     data.FormTarget // 当前锁内页面版本
	Tenant     int64           // 企业
	Book       int64           // 账套
	Member     int64           // 当前经办成员
	Binding    int64           // 当前经办绑定
	Actor      string          // 当前经办自然人
	OwnerEpoch int64           // 当前经办代次
	Permitted  []string        // 本次可写照片字段
	Digest     string          // 上传时的经办人及代次摘要
	Command    int64           // 上传命令
	Session    roles.Actor     // 当前登录账号
	Replay     bool            // 已合件回执
	Asset      int64           // 已归单原件
	Edition    int64           // 已归单版本
}

// PrepareProxyUpload 核验当前经办与代录方式后登记或回读本次上传命令。
func (w Workflow) PrepareProxyUpload(ctx context.Context, q ProxyUploadCommand) (ProxyUpload, error) {
	if q.Request == "" || q.Digest == "" || q.Target.Case <= 0 {
		return ProxyUpload{}, ErrInvalid
	}
	var out ProxyUpload
	err := w.runPERScope(ctx, &data.PERApprovalScope{Case: q.Target.Case}, true, func(x *workSession) error {
		rows, err := x.approvalTickets(q.Target.Case)
		if err != nil || len(rows) != 1 {
			return ErrForbidden
		}
		// 核准此次上传所依赖的办理资格。
		t := rows[0]
		work, err := t.proxyUploadWork(q.Category)
		if err != nil {
			return err
		}
		out, err = work.bindProxyUpload(q)
		return err
	})
	return out, err
}

// proxyUploadWork 重新核验当前经办身份、代录方式和当前门店资料矩阵。
func (t *approvalTicket) proxyUploadWork(category string) (*VerifyWork, error) {
	if t.owners == nil || t.row.FormKey != "entry" || !t.matchesDocket(t.owners.docket) {
		return nil, ErrForbidden
	}
	d := t.owners.docket
	field := proxyUploadField(category)
	// 只有当前经办、代录稿且处于代录可办阶段才可上传。
	if field == "" || d.FillMode != "PROXY" || t.me == nil || int64(t.me.MembershipID) != d.OwnerMember || t.me.BindingID != d.OwnerBindingID {
		return nil, ErrForbidden
	}
	if !t.handlerPermit(t.me, "proxyFill", d.Stage) {
		return nil, ErrForbidden
	}
	fields, err := perstore.LoadFieldVersions(t.ctx, t.Tx.Client(), d.TenantID, []string{d.CompanyKey})
	if err != nil {
		return nil, err
	}
	// 同一门店使用当前资料版。
	f, ok := fields.Resolve(d.CompanyKey, d.OrgID)
	if !ok {
		return nil, ErrForbidden
	}
	return &VerifyWork{t: t, Doc: d, Fields: f, Now: t.Now, Zone: t.team.Book.TimeZone, Actor: workActor(t.me), Account: t.Actor, Epoch: t.Actor.Epoch, Aliases: t.aliases}, nil
}

// proxyUploadField 照片槽位对应的资料字段，未知类别不授权。
func proxyUploadField(category string) string {
	switch category {
	case "ENTRY_FORM":
		return "registration"
	case "OTHER":
		return "materials"
	case "BANK_CARD":
		return "bank.photo"
	case "ID_FRONT", "ID_BACK", "ID_BOTH", "ID_INFO":
		return "identity.photo"
	}
	return ""
}

// bindProxyUpload 检查照片可写项并登记或回读本次上传命令。
func (x *VerifyWork) bindProxyUpload(q ProxyUploadCommand) (ProxyUpload, error) {
	d := x.Doc
	field := proxyUploadField(q.Category)
	_, allowed := x.FieldRight("proxyFill", []string{field})
	if !allowed {
		return ProxyUpload{}, ErrForbidden
	}
	out := ProxyUpload{Target: data.FormTarget{Case: d.CaseID, Revision: d.RevisionID, Version: d.Version, Epoch: d.FillEpoch},
		Tenant: d.TenantID, Book: d.BookID, Member: int64(x.Actor.MemberID), Binding: x.Actor.BindingID, Actor: x.Actor.PersonKey,
		OwnerEpoch: d.OwnerEpoch, Permitted: []string{field}, Session: x.Account}
	// 接手或换代后即使文件相同也不能借用原命令。
	q.Digest = orgDigest(q.Digest, d.OwnerEpoch, x.Actor)
	out.Digest = q.Digest
	row, err := x.uploadCommand(q)
	if err != nil {
		return ProxyUpload{}, err
	}
	out.Command = row.ID
	return out.checkUpload(q, row)
}

// checkUpload 回执重读不改原单，其余情况逐项校验当前版本。
func (out ProxyUpload) checkUpload(q ProxyUploadCommand, row *ent.HcmCommand) (ProxyUpload, error) {
	// 已合件命令在结果引用记录原件定位，仅供合件重试回读。
	if strings.HasPrefix(row.ResultRef, "asset:") && q.Replay {
		asset, edition, ok := uploadAttachedRef(row.ResultRef)
		if !ok {
			return ProxyUpload{}, ErrConflict
		}
		out.Replay, out.Asset, out.Edition = true, asset, edition
		return out, nil
	}
	// 新请求或未合件重试必须仍持有页面版本；已合件重试只回读结果。
	if out.Target.Revision != q.Target.Revision || out.Target.Version != q.Target.Version || out.Target.Epoch != q.Target.Epoch {
		return ProxyUpload{}, ErrConflict
	}
	return out, nil
}

// uploadCommand 按请求号回读原上传命令，首次登记只记摘要不存文件内容。
func (x *VerifyWork) uploadCommand(q ProxyUploadCommand) (*ent.HcmCommand, error) {
	d := x.Doc
	row, err := x.t.Tx.HcmCommand.Query().Where(hcmcommand.TenantID(d.TenantID), hcmcommand.BookID(d.BookID),
		hcmcommand.ActorKey(x.Actor.PersonKey), hcmcommand.ActionCode("PER_PROXY_PHOTO"), hcmcommand.RequestKey(q.Request)).Only(x.t.ctx)
	if err == nil {
		if row.ObjectKey != caseRef(d.CaseID) || row.Outcome != "COMPLETED" || row.RequestDigest != q.Digest {
			return nil, ErrConflict
		}
		return row, nil
	}
	// 只有确认没有历史命令才允许登记。
	if !ent.IsNotFound(err) {
		return nil, err
	}
	return x.t.Tx.HcmCommand.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetActorKey(x.Actor.PersonKey).
		SetActionCode("PER_PROXY_PHOTO").SetObjectKey(caseRef(d.CaseID)).SetRequestKey(q.Request).SetRequestDigest(q.Digest).
		SetTraceID(rand.Text()).SetOutcome("COMPLETED").SetResultRef(fmt.Sprint(d.RevisionID)).Save(x.t.ctx)
}

// uploadAttachedRef 解析已归单命令记录的原件定位。
func uploadAttachedRef(ref string) (int64, int64, bool) {
	var asset, edition int64
	if !strings.HasPrefix(ref, "asset:") {
		return 0, 0, false
	}
	if _, err := fmt.Sscanf(ref, "asset:%d:%d", &asset, &edition); err != nil || asset <= 0 || edition <= 0 {
		return 0, 0, false
	}
	return asset, edition, true
}
