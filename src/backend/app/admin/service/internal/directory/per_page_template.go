// 导入与启用的模板下拉、核对门店和未过期的本人批次。
package directory

import (
	"context"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	cmd "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	bind "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	up "go-wind-admin/app/admin/service/internal/data/ent/hcmperupload"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"slices"
	"time"
)

// IntakeOptions 不发放登记号，不默认选择第一个门店。
func (s SelfAccess) IntakeOptions(ctx context.Context) (*api.IntakeReply, error) {
	return readPersonnel(ctx, s, func(ctx context.Context, r personnelRead) (*api.IntakeReply, error) {
		day, err := time.Parse(time.DateOnly, r.q.Date)
		if err != nil {
			return nil, err
		}
		l := perstore.Lookup{Tenant: r.q.Tenant, Book: r.q.Book, Day: day}
		choices, err := l.FileTemplates(ctx, r.db)
		if err != nil {
			return nil, err
		}
		// 旧绑定不能凭仍在有效期内的会话继承别人的预检。
		id, err := r.db.HcmPersonBinding.Query().Where(bind.UserID(int64(s.User.UserID)), bind.PersonKey(r.q.Actor), bind.BoundAtLTE(r.q.At), bind.EndedAtIsNil()).OnlyID(ctx)
		if err != nil {
			return nil, roles.ErrForbidden
		}
		return r.templatePage(ctx, choices, id, day)
	})
}

// templatePage 模板键只在可下载时返回，核对人只能选择本人核对范围。
func (r personnelRead) templatePage(ctx context.Context, choices []perstore.FileTemplate, id int64, day time.Time) (*api.IntakeReply, error) {
	out := &api.IntakeReply{State: "OPTIONS"}
	scopes := map[string]map[int64]*api.IntakeOption{}
	for _, row := range r.proof.Rows {

		if key, ok := r.matchStore(row.ObjectID, "enroll_check"); ok && key == row.Key {
			out.Options = append(out.Options, &api.IntakeOption{ObjectId: row.ObjectID, Store: key, Kind: "HISTORY_CHECK"})
		}
		// 经办和核对分别授权，不能借核对权限下载。
		for _, c := range choices {
			o := r.templateOption(c, row.ObjectID, row.Key)
			if o == nil {
				continue
			}
			out.Options = append(out.Options, o)
			if o.Kind == "ENTRY" {
				addTemplateScope(scopes, id, c.ID, o)
			}
		}
	}
	return r.finishOptions(ctx, out, scopes, day)
}

// addTemplateScope 与原收件命令使用同一对象键和原版模板号。
func addTemplateScope(all map[string]map[int64]*api.IntakeOption, binding, version int64, o *api.IntakeOption) {
	x := importSession{object: o.ObjectId, store: o.Store, binding: binding}
	key := x.objectKey()
	if all[key] == nil {
		all[key] = map[int64]*api.IntakeOption{}
	}
	all[key][version] = o
}

// templateOption 两类导入使用不同文件权。
func (r personnelRead) templateOption(c perstore.FileTemplate, object, key string) *api.IntakeOption {
	action := "import"
	if c.Kind == "HISTORY" {
		action = "enroll_submit"
	}
	id, err := parseStore(key)
	store, ok := r.matchStore(object, action)
	if err != nil || !ok || store != key || !slices.Contains(c.Units, int64(id)) {
		return nil
	}
	return &api.IntakeOption{Kind: c.Kind, Store: key, ObjectId: object, Company: &c.Company, TemplateKey: &c.Key}
}

// finishOptions 合并名称查询并对重复授权来源去重。
func (r personnelRead) finishOptions(ctx context.Context, out *api.IntakeReply, scopes map[string]map[int64]*api.IntakeOption, day time.Time) (*api.IntakeReply, error) {
	keys := dedupOptions(out)
	if len(keys) == 0 {
		return nil, roles.ErrForbidden
	}
	names, err := data.LoadPersonnelNames(ctx, r.db, data.NameBatch{Tenant: uint32(r.q.Tenant), Book: r.q.Book, Day: day, Rows: keys})
	if err != nil {
		return nil, err
	}
	for i, k := range names {
		out.Options[i].StoreName = k.Store
	}
	return out, r.templateUploads(ctx, scopes, out)
}

// dedupOptions 多份权限只展示一次。
func dedupOptions(out *api.IntakeReply) []data.NameKeys {
	seen := map[[3]string]bool{}
	var keys []data.NameKeys
	for _, o := range out.Options {
		k := [3]string{o.ObjectId, o.Kind, o.GetTemplateKey()}
		if seen[k] {
			continue
		}
		seen[k] = true
		out.Options[len(keys)] = o
		keys = append(keys, data.NameKeys{Store: o.Store})
	}
	out.Options = out.Options[:len(keys)]
	return keys
}

// templateUploads 先按当前人员范围和原件截止筛选，再关联原命令。
func (r personnelRead) templateUploads(ctx context.Context, scopes map[string]map[int64]*api.IntakeOption, out *api.IntakeReply) error {
	if len(scopes) == 0 {
		return nil
	}
	rows, err := r.db.HcmPerUpload.Query().Where(up.TenantID(r.q.Tenant), up.BookID(r.q.Book), up.MemberID(r.q.Member), up.ActorKey(r.q.Actor), up.DeadlineGT(r.q.At), up.StateIn("RECEIVING", "ATTACHED")).Order(ent.Desc(up.FieldID)).All(ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	var ids []int64
	for _, v := range rows {
		ids = append(ids, v.CommandID)
	}
	// 工作簿之外的照片上传、其他绑定和其他门店均不返回。
	list, err := r.db.HcmCommand.Query().Where(cmd.TenantID(r.q.Tenant), cmd.BookID(r.q.Book), cmd.ActionCode("PER_INTAKE_FILE"), cmd.IDIn(ids...)).All(ctx)
	if err != nil {
		return err
	}
	return appendBatches(out, rows, list, scopes)
}

// appendBatches 同命令的多次上传只展示最后一次。
func appendBatches(out *api.IntakeReply, rows []*ent.HcmPerUpload, list []*ent.HcmCommand, scopes map[string]map[int64]*api.IntakeOption) error {
	byID := map[int64]*ent.HcmCommand{}
	for _, v := range list {
		byID[v.ID] = v
	}
	for _, v := range rows {
		if c := byID[v.CommandID]; c != nil {
			addOpenBatch(out, v, c, scopes[c.ObjectKey])
			delete(byID, v.CommandID)
		}
	}
	return nil
}

// addOpenBatch 复用原声明中的模板版本，不给文件摘要或文件内容。
func addOpenBatch(out *api.IntakeReply, v *ent.HcmPerUpload, c *ent.HcmCommand, options map[int64]*api.IntakeOption) {
	var id int64
	if _, err := fmt.Sscanf(c.ResultRef, "%d/", &id); err != nil || options[id] == nil {
		return
	}
	o := options[id]
	out.Batches = append(out.Batches, &api.IntakeBatch{ObjectId: o.ObjectId, TemplateKey: o.GetTemplateKey(), RequestId: c.RequestKey, State: v.State, FirstAt: v.FirstAt.UTC().Format(time.RFC3339Nano), Deadline: v.Deadline.UTC().Format(time.RFC3339Nano)})
}
