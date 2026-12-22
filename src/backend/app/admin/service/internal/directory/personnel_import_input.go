// 接收时冻结预检所需字段与来源内容，防止组装期间换人或换版本。
package directory

import (
	"context"
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// importPlan 元数据存于私有文件，原始字段不进入受理表。
type importPlan struct {
	perfile.Options
	Source, Raw, Template string
	Object, Request       string
}

// importInput 校验与分块无关的输入，后续重传仍须一致。
func importInput(q *api.PersonnelImportPartRequest) (importPlan, error) {
	o := perfile.Options{Mode: q.Mode, Tab: q.Tab, Format: q.Format, Mapping: q.Mapping, First: q.First, Last: q.Last}
	p := importPlan{Options: o, Source: q.Source, Raw: q.Digest, Template: q.Version, Object: q.ObjectId, Request: q.RequestId}
	if !validKey(p.Request) || !per.TermReference(p.Source) || p.Template != perfile.Version || p.Last == "" || p.Mode != "CREATE" && p.Mode != "UPDATE" {
		return p, roles.ErrInvalid
	}
	if _, err := per.BusinessPeriod(p.First, p.Last); err != nil || len(p.Mapping) > perfile.MaxCols {
		return p, roles.ErrInvalid
	}
	// 来源期间必须是有效的业务日期。
	if _, err := perfile.Template(p.Tab, p.Format); err != nil {
		return p, roles.ErrInvalid
	}
	return p, nil
}

// importUpload 临时文件写入和大消息拼接均在事务外。
type importUpload struct {
	plan       importPlan
	chunks     perstore.ImportChunks
	file, meta *perstore.MaterialObject
	keep       bool
}

// ImportPart 每个块都核实授权，最后一块重新锁定后建立唯一命令。
func (s SelfAccess) ImportPart(ctx context.Context, q *api.PersonnelImportPartRequest) (*api.PersonnelImportProgressReply, error) {
	p, err := importInput(q)
	if err != nil {
		return nil, err
	}
	u := &importUpload{plan: p}
	if err = s.fileWork(ctx, p.Object, false, u.prepare); err != nil {
		return nil, err
	}
	u.chunks.Parts = q.Parts
	u.file, err = u.chunks.Receive(q.Part, q.Content)
	if err != nil {
		return nil, err
	}
	// 非末块只确认分片，不产生已受理的业务命令。
	if u.file == nil {
		return &api.PersonnelImportProgressReply{State: "RECEIVING", ReceivedPart: q.Part}, nil
	}
	defer u.discard()
	return u.accept(ctx, s)
}

// prepare 身份代次、绑定、来源和原始内容都参与分块归属判定。
func (u *importUpload) prepare(x *importSession) error {
	u.plan.Store = x.store
	scope := orgDigest([]any{x.Actor.TenantID, x.Actor.BookID, accessPrincipal(x.Actor), x.binding, u.plan})
	u.chunks = perstore.ImportChunks{Scope: scope, Format: u.plan.Format, Digest: u.plan.Raw}
	return nil
}

// discard 提交成功的原件仍供恢复读取，未关联的文件及时释放。
func (u *importUpload) discard() {
	cleanup.Finish(u.chunks.Remove)
	if u.keep {
		return
	}
	cleanup.Finish(u.file.Discard)
	if u.meta != nil {
		cleanup.Finish(u.meta.Discard)
	}
}

// accept 在锁外封存选项，再核受理和原请求的一致性。
func (u *importUpload) accept(ctx context.Context, s SelfAccess) (*api.PersonnelImportProgressReply, error) {
	raw, err := json.Marshal(u.plan)
	if err != nil || len(raw) > 65536 {
		return nil, roles.ErrInvalid
	}
	u.meta, err = perstore.StageImport("json", raw)
	if err != nil {
		return nil, err
	}
	return u.commit(ctx, s)
}

// commit 失败或复用时只移除本次临时对象。
func (u *importUpload) commit(ctx context.Context, s SelfAccess) (*api.PersonnelImportProgressReply, error) {
	var reply *api.PersonnelImportProgressReply
	var err error
	err = s.fileWork(ctx, u.plan.Object, true, func(x *importSession) error {
		reply, err = x.receive(u)
		return err
	})
	if err != nil {
		// 只有数据库提交成功才允许保留文件。
		u.keep = false
		return nil, err
	}
	s.scheduleImport(u.plan.query(), reply)
	return reply, nil
}

// query 回查只允许沿用原请求号与门店。
func (p importPlan) query() *api.PersonnelImportQueryRequest {
	return &api.PersonnelImportQueryRequest{ObjectId: p.Object, RequestId: p.Request}
}

// signature 与核准模板的适用条件完全一致才允许转交候选确认。
func (x *importSession) signature(p importPlan) (string, error) {
	expected := perstore.ImportPolicy{Book: fmt.Sprint(x.Actor.BookID), Store: x.store, Source: p.Source, Mode: p.Mode, Tab: p.Tab,
		Template: p.Template, Mapping: orgDigest(p.Mapping)}
	q := perstore.Lookup{Tenant: x.access.q.Tenant, Book: x.Actor.BookID, Day: x.validToday(), Store: x.store, Key: p.Source}
	return q.ImportRule(x.ctx, x.Tx.Client(), expected)
}
