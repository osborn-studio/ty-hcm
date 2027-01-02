// 本人专用入口只核登录令牌、单据和当前版本，不复用选账、角色或人员编号。
package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// 本人入口专用错误文案，映射为 409 并明确提示下一步。
var (
	errSelfVersion  = errors.New("资料版本已变化，请重新读取后再操作")
	errSelfInReview = errors.New("资料正在审核中，请先撤回或退回后再修改")
)

// ReadMyEntry 只按本人可见范围投影安排、资料和进度。
func (s *Platform) ReadMyEntry(ctx context.Context, q *api.MyEntryViewQuery) (*api.MyEntryView, error) {
	return draftResult(personnelAction(ctx, func(ctx context.Context) (*api.MyEntryView, error) {
		svc, err := s.selfService()
		if err != nil {
			return nil, err
		}
		if q == nil || q.CaseId <= 0 || !draftBody(ctx, q) {
			return nil, roles.ErrInvalid
		}
		// 读取同样在事务内从专用会话重新定位本人单据。
		view, err := selfRetry(ctx, s.Database, func(ctx context.Context, tx *ent.Tx) (SelfView, error) {
			return s.readSelf(ctx, tx, svc, q.CaseId)
		})
		if err != nil {
			return nil, err
		}
		if view.reauthenticate {
			return nil, identity.ErrUnauthenticated
		}
		return projectSelfView(view), nil
	}))
}

// readSelf 先取企业控制行再锁本单。查看记录要引用账套和绑定，颠倒次序会与办理方互等。
func (s *Platform) readSelf(ctx context.Context, tx *ent.Tx, svc SelfService, id int64) (SelfView, error) {
	scope, err := s.auth.EntrySession(ctx, token(ctx), id, "STATUS")
	if err != nil {
		return SelfView{}, err
	}
	if _, err = roles.LockPersonnel(ctx, tx, selfActor(scope), roles.AccountOperation{}); err != nil {
		return SelfView{}, err
	}
	return svc.Read(ctx, tx, token(ctx), id)
}

// SaveMyEntry 暂存本人资料，重试只返回已经受理的同一版本。
func (s *Platform) SaveMyEntry(ctx context.Context, in *api.MyEntryChange) (*api.MyEntryReceipt, error) {
	return s.selfChange(ctx, in, false)
}

// DeclareMyEntry 带真实性声明提交或补交，证据与原单切步同一次提交。
func (s *Platform) DeclareMyEntry(ctx context.Context, in *api.MyEntryChange) (*api.MyEntryReceipt, error) {
	return s.selfChange(ctx, in, true)
}

// selfChange 保存与声明共用命令、锁定和回执。
func (s *Platform) selfChange(ctx context.Context, in *api.MyEntryChange, declare bool) (*api.MyEntryReceipt, error) {
	return draftResult(personnelAction(ctx, func(ctx context.Context) (*api.MyEntryReceipt, error) {
		if _, err := s.selfService(); err != nil {
			return nil, err
		}
		if in == nil || !draftBody(ctx, in) || !selfChangeInput(in, declare) {
			return nil, roles.ErrInvalid
		}
		// 写入、锁内复核和命令登记均在同一事务完成。
		out, err := selfAttempt(ctx, s.Database, func(ctx context.Context, tx *ent.Tx) (*api.MyEntryReceipt, error) {
			return s.submitSelf(ctx, tx, in, declare)
		})
		if err != nil {
			return nil, err
		}
		return out, nil
	}))
}

// submitSelf 在本人锁内新建或复用命令，再次核对目标版本后转交公共流程。
func (s *Platform) submitSelf(ctx context.Context, tx *ent.Tx, in *api.MyEntryChange, declare bool) (*api.MyEntryReceipt, error) {
	action := selfChangeAction(declare)
	scope, err := s.auth.EntrySession(ctx, token(ctx), in.CaseId, action)
	if err != nil {
		return nil, err
	}
	if _, err = roles.LockPersonnel(ctx, tx, selfActor(scope), roles.AccountOperation{}); err != nil {
		return nil, err
	}
	e, err := data.LoadSelfEntry(ctx, tx, scope, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	run := selfSubmitRun{platform: s, ctx: ctx, tx: tx, entry: e, in: in, action: action, declare: declare}
	return run.execute()
}

// selfChangeAction 保存与声明使用不同动作码，补交沿用声明动作。
func selfChangeAction(declare bool) string {
	if declare {
		return "SUBMIT"
	}
	return "SAVE"
}

// selfSubmitRun 一次本人保存或声明在锁内事务的逐步执行。
type selfSubmitRun struct {
	platform *Platform
	ctx      context.Context
	tx       *ent.Tx
	entry    data.SelfEntry
	in       *api.MyEntryChange
	action   string
	declare  bool
}

// execute 先复用原受理，再核对版本并写入。
func (r selfSubmitRun) execute() (*api.MyEntryReceipt, error) {
	row, replay, err := r.command()
	if err != nil {
		return nil, err
	}
	if replay {
		return selfReplay(r.ctx, r.tx, r.entry, row)
	}
	if err = r.checkVersion(); err != nil {
		return nil, err
	}
	svc, err := r.platform.selfService()
	if err != nil {
		return nil, err
	}
	// 公共流程在同一事务内复核身份、掩码并写证据。
	if err = svc.Change(r.ctx, r.tx, r.input()); err != nil {
		return nil, err
	}
	return r.finish(row)
}

// command 同一请求号先回读已受理结果，断网重试不能误判版本冲突。
func (r selfSubmitRun) command() (*ent.HcmCommand, bool, error) {
	code := selfSaveCommand
	if r.declare {
		code = selfSubmitCommand
	}
	digest, err := r.platform.selfIntent(r.entry, r.intent())
	if err != nil {
		return nil, false, err
	}
	return selfCommand(r.ctx, r.tx, r.entry, selfCommandKey{Code: code, Request: r.in.RequestId, Digest: digest})
}

// checkVersion 新请求才核对页面版本，旧页面不能覆盖已推进的填写稿。
func (r selfSubmitRun) checkVersion() error {
	t := r.entry.Form.Target
	if t.Revision != r.in.Revision || t.Version != r.in.Version || t.Epoch != r.in.Epoch {
		return errSelfVersion
	}
	return nil
}

// input 只传本页定位、掩码值与真实性声明。
func (r selfSubmitRun) input() SelfInput {
	q := SelfInput{Token: token(r.ctx), Target: r.entry.Form.Target, Action: r.action, Request: r.in.RequestId,
		Mask: r.in.Mask, Values: r.in.Values, Confirm: r.in.Confirm, Truth: r.in.Truth}
	if r.declare && r.entry.Form.Stage == "SUPPLEMENT" {
		q.Action = "SUPPLEMENT"
	}
	return q
}

// finish 记录已提交版本，回执只返回本单号和当前步骤。
func (r selfSubmitRun) finish(row *ent.HcmCommand) (*api.MyEntryReceipt, error) {
	docket, err := r.entry.AuditChange(r.ctx, r.tx, row)
	if err != nil {
		return nil, err
	}
	if err = row.Update().SetResultRef(fmt.Sprint(docket.Version)).Exec(r.ctx); err != nil {
		return nil, err
	}
	return &api.MyEntryReceipt{CaseId: docket.CaseID, Version: docket.Version, Stage: docket.Stage}, nil
}

// selfReplay 相同请求号只回执当前版本，不能再次执行原写入。
func selfReplay(ctx context.Context, tx *ent.Tx, e data.SelfEntry, row *ent.HcmCommand) (*api.MyEntryReceipt, error) {
	if row.ResultRef == "" {
		return nil, errSelfVersion
	}
	docket, err := tx.HcmPerDocket.Get(ctx, e.Row.ID)
	if err != nil {
		return nil, err
	}
	return &api.MyEntryReceipt{CaseId: docket.CaseID, Version: docket.Version, Stage: docket.Stage}, nil
}

// selfCommandKey 本人命令按动作、请求号和摘要唯一识别。
type selfCommandKey struct {
	Code    string
	Request string
	Digest  string
}

// selfCommand 请求号唯一，对象和摘要不符时拒绝复用。
func selfCommand(ctx context.Context, tx *ent.Tx, e data.SelfEntry, key selfCommandKey) (*ent.HcmCommand, bool, error) {
	row, err := tx.HcmCommand.Query().Where(hcmcommand.TenantID(e.Row.TenantID), hcmcommand.BookID(e.Row.BookID),
		hcmcommand.ActorKey(e.CommandActor()), hcmcommand.ActionCode(key.Code), hcmcommand.RequestKey(key.Request)).Only(ctx)
	if err == nil {
		if row.ObjectKey != fmt.Sprintf("case:%d", e.Row.CaseID) || row.Outcome != "COMPLETED" || row.RequestDigest != key.Digest {
			return nil, false, roles.ErrConflict
		}
		return row, true, nil
	}
	if !ent.IsNotFound(err) {
		return nil, false, err
	}
	// 首次请求登记命令，结果引用先指向原修订。
	obj := fmt.Sprintf("case:%d", e.Row.CaseID)
	row, err = tx.HcmCommand.Create().SetTenantID(e.Row.TenantID).SetBookID(e.Row.BookID).SetActorKey(e.CommandActor()).
		SetActionCode(key.Code).SetObjectKey(obj).SetRequestKey(key.Request).SetRequestDigest(key.Digest).
		SetTraceID(fmt.Sprintf("%x", rand.Text())).SetOutcome("COMPLETED").SetResultRef(fmt.Sprint(e.Row.RevisionID)).Save(ctx)
	return row, false, err
}

// intent 掩码顺序和允许的数字分隔不改变业务意图，原始资料不写入命令。
func (r selfSubmitRun) intent() []any {
	in := r.in
	mask := slices.Clone(in.Mask)
	slices.Sort(mask)
	edit := EntryEdit{Values: maps.Clone(in.Values)}
	// 仅声明时，空集合与未传必须沿用相同的受理摘要，否则同号重试会被当作修改。
	if len(mask) == 0 && len(edit.Values) == 0 {
		mask, edit.Values = nil, nil
	}
	for key, val := range in.Values {
		if !edit.clean(key, val) {
			edit.Values[key] = val
		}
	}
	return []any{in.CaseId, in.Revision, in.Version, in.Epoch, r.action, in.RequestId, mask, edit.Values, in.Confirm, in.Truth}
}

// selfIntent 每个新请求和回查都先取当前企业凭据，禁止缺密钥时降级。
func (p *Platform) selfIntent(e data.SelfEntry, values []any) (string, error) {
	store, err := (SelfPortImpl{Materials: p.Materials}).store(e.Row.TenantID)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal([]any{e.CommandActor(), values})
	if err != nil {
		return "", err
	}
	defer clear(raw)
	return store.Keys.EntryIntent(e.Row.TenantID, raw)
}

// selfChangeInput 只接受当前页面的完整定位和最小变更集合。
func selfChangeInput(in *api.MyEntryChange, declare bool) bool {
	if !entryRequest.MatchString(in.RequestId) || in.CaseId <= 0 || in.Revision <= 0 || in.Version <= 0 || in.Epoch <= 0 {
		return false
	}
	if in.Action != "" || len(in.Mask) != len(in.Values) || len(in.Mask) > 32 {
		return false
	}
	// 掩码不得重复，值必须逐个非空。
	seen := map[string]bool{}
	for _, key := range in.Mask {
		if seen[key] || in.Values[key] == "" {
			return false
		}
		seen[key] = true
	}
	if declare {
		return in.Truth
	}
	return !in.Truth && len(in.Confirm) == 0 && len(in.Mask) > 0
}

// UploadMyEntryPhoto 声明、分块和合件共用同一上传意图与本单版本。
func (s *Platform) UploadMyEntryPhoto(ctx context.Context, in *api.MyEntryUpload) (*api.MyEntryUploadReply, error) {
	return draftResult(personnelAction(ctx, func(ctx context.Context) (*api.MyEntryUploadReply, error) {
		if s.auth == nil || s.Database == nil || s.Materials == nil {
			return nil, errSelfUnavailable()
		}
		if in == nil || !draftBody(ctx, in) {
			return nil, roles.ErrInvalid
		}
		run := selfUploadRun{platform: s, ctx: viewer.NewSystemViewerContext(ctx), in: in}
		return run.route()
	}))
}

// selfUploadRun 一次本人上传请求在专用会话内完成目标复核与分块处理。
type selfUploadRun struct {
	platform *Platform
	ctx      context.Context
	in       *api.MyEntryUpload
}

// execute 先核专用会话和页面版本，再按阶段处理本次上传。
func (r selfUploadRun) execute() (*api.MyEntryUploadReply, error) {
	scope, err := r.scope()
	if err != nil {
		return nil, err
	}
	if reply, ok, err := r.attachReplay(scope); ok || err != nil {
		return reply, err
	}
	// 未归单的请求再按当前页面版本复核目标。
	target := data.FormTarget{Case: r.in.CaseId, Revision: r.in.Revision, Version: r.in.Version, Epoch: r.in.Epoch}
	e, err := r.platform.selfTarget(r.ctx, scope, target)
	if err != nil {
		return nil, err
	}
	if err = r.checkPhase(e); err != nil {
		return nil, err
	}
	return r.upload(scope, e)
}

// attachReplay 合件响应丢失后按原请求回读已归单定位，不重复归单或追加原件。
func (r selfUploadRun) attachReplay(scope identity.EntryScope) (*api.MyEntryUploadReply, bool, error) {
	if r.in.Phase != "ATTACH" {
		return nil, false, nil
	}
	var out *api.MyEntryUploadReply
	err := selfAttempt0(r.ctx, r.platform.Database, func(ctx context.Context, tx *ent.Tx) error {
		row, err := selfUploadCommand(ctx, tx, scope, r)
		if err != nil || row == nil {
			return err
		}
		asset, edition, ok := selfAttachedRef(row.ResultRef)
		if !ok {
			return nil
		}
		// 回执只返回已落库的原件号与版次。
		out = &api.MyEntryUploadReply{UploadId: row.ID, CommandId: row.ID, State: "ATTACHED", AssetId: asset, AssetEdition: edition}
		return nil
	})
	return out, out != nil, err
}

// selfUploadCommand 按当前本人命令键查找上传受理，缺少时不创建。
func selfUploadCommand(ctx context.Context, tx *ent.Tx, scope identity.EntryScope, r selfUploadRun) (*ent.HcmCommand, error) {
	if _, err := roles.LockPersonnel(ctx, tx, selfActor(scope), roles.AccountOperation{}); err != nil {
		return nil, err
	}
	// 当前本人单据重新核验后才查询命令。
	e, err := data.LoadSelfEntry(ctx, tx, scope, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	row, err := tx.HcmCommand.Query().Where(hcmcommand.TenantID(e.Row.TenantID), hcmcommand.BookID(e.Row.BookID),
		hcmcommand.ActorKey(e.CommandActor()), hcmcommand.ActionCode(selfAssetCommand), hcmcommand.RequestKey(r.in.RequestId)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return r.verifyUploadReceipt(e, row)
}

// verifyUploadReceipt 业务版本变化后也必须按原意图回放。
func (r selfUploadRun) verifyUploadReceipt(e data.SelfEntry, row *ent.HcmCommand) (*ent.HcmCommand, error) {
	// 回执已提交后从原件回执还原服务端版号，未提交则交后续锁内流程。
	_, edition, attached := selfAttachedRef(row.ResultRef)
	if !attached {
		return nil, nil
	}
	if r.in.Edition == 0 {
		r.in.Edition = edition
	}
	// 命令对象和摘要必须属于本单本次上传。
	digest, err := r.digest(e)
	if err != nil {
		return nil, err
	}
	if row.Outcome != "COMPLETED" || row.ObjectKey != fmt.Sprintf("case:%d", e.Row.CaseID) || row.RequestDigest != digest {
		return nil, roles.ErrConflict
	}
	return row, nil
}

// selfAttachedRef 解析已合件命令保存的原件定位。
func selfAttachedRef(ref string) (int64, int64, bool) {
	var asset, edition int64
	if _, err := fmt.Sscanf(ref, "asset:%d:%d", &asset, &edition); err != nil || asset <= 0 {
		return 0, 0, false
	}
	return asset, edition, true
}

// scope 每次上传都从当前专用会话重新定位本人与单据。
func (r selfUploadRun) scope() (identity.EntryScope, error) {
	return r.platform.auth.EntrySession(r.ctx, token(r.ctx), r.in.CaseId, "UPLOAD")
}

// upload 取正式材料仓储和命令后处理本次分块或合件。
func (r selfUploadRun) upload(scope identity.EntryScope, e data.SelfEntry) (*api.MyEntryUploadReply, error) {
	store, err := r.store(e)
	if err != nil {
		return nil, err
	}
	cmd, err := r.command(scope, e)
	if err != nil {
		return nil, err
	}
	// 目标与文件元数据只取服务端核过的本单。
	return projectUpload(r.ctx, r.materials(scope, e, store, cmd), r.plan(e, store, cmd), r.in)
}

// checkPhase 首传必须由服务端计算下一版，不接受页面自报版号。
func (r selfUploadRun) checkPhase(e data.SelfEntry) error {
	p := data.UploadPlan{Category: r.in.Category, Sequence: r.in.Sequence}
	next, err := e.NextEntryEdition(r.ctx, r.platform.Database, p)
	if err != nil {
		return err
	}
	if r.in.Edition != 0 && r.in.Edition != next {
		return roles.ErrConflict
	}
	r.in.Edition = next
	return nil
}

// store 取本单企业的正式材料仓储，缺密钥或连接即停办。
func (r selfUploadRun) store(e data.SelfEntry) (data.SecretRepo, error) {
	store := r.platform.Materials(e.Row.TenantID)
	if store.DB == nil || store.Keys == nil {
		return data.SecretRepo{}, errSelfUnavailable()
	}
	return store, nil
}

// command 上传意图命令在本人锁内登记或复用。
func (r selfUploadRun) command(scope identity.EntryScope, e data.SelfEntry) (*ent.HcmCommand, error) {
	cmd, err := selfAttempt(r.ctx, r.platform.Database, func(ctx context.Context, tx *ent.Tx) (*ent.HcmCommand, error) {
		if _, err := roles.LockPersonnel(ctx, tx, selfActor(scope), roles.AccountOperation{}); err != nil {
			return nil, err
		}
		digest, err := r.digest(e)
		if err != nil {
			return nil, err
		}
		row, _, err := selfCommand(ctx, tx, e, selfCommandKey{Code: selfAssetCommand, Request: r.in.RequestId, Digest: digest})
		return row, err
	})
	return cmd, err
}

// materials 以同一命令和页面版本构造材料归单仓储。
func (r selfUploadRun) materials(scope identity.EntryScope, e data.SelfEntry, store data.SecretRepo, cmd *ent.HcmCommand) data.EntryMaterials {
	store.Session = selfActor(scope)
	return data.EntryMaterials{Store: store, Command: cmd.ID,
		Write: data.SelfWrite{Session: scope, Target: e.Form.Target, At: time.Now().UTC(), Store: store}}
}

// plan 上传目标与文件元数据来自服务端核过的本单。
func (r selfUploadRun) plan(e data.SelfEntry, store data.SecretRepo, cmd *ent.HcmCommand) data.UploadPlan {
	m := r.materials(e.Scope(), e, store, cmd)
	return data.UploadPlan{Tenant: e.Row.TenantID, Book: e.Row.BookID, Case: e.Row.CaseID, Member: int64(e.Scope().Member),
		Binding: e.Scope().Binding, Actor: e.Subject(), Command: cmd.ID, Target: m.UploadTarget(), Category: r.in.Category,
		Sequence: r.in.Sequence, Edition: r.in.Edition, Extension: r.in.Extension, Size: r.in.Size, Digest: r.in.Digest}
}

// selfTarget 重新读取本单并核对页面版本，取消或换版后拒绝。
func (s *Platform) selfTarget(ctx context.Context, scope identity.EntryScope, target data.FormTarget) (data.SelfEntry, error) {
	e, err := selfAttempt(ctx, s.Database, func(ctx context.Context, tx *ent.Tx) (data.SelfEntry, error) {
		return data.LoadSelfEntry(ctx, tx, scope, time.Now().UTC())
	})
	if err != nil {
		return data.SelfEntry{}, err
	}
	if e.Form.Target != target {
		return data.SelfEntry{}, errSelfVersion
	}
	if e.Form.Stage != "FILL" && e.Form.Stage != "SUPPLEMENT" {
		return data.SelfEntry{}, roles.ErrForbidden
	}
	return e, nil
}

// projectUpload 三个阶段的受理结果只返回进度和归单定位。
func projectUpload(ctx context.Context, m data.EntryMaterials, p data.UploadPlan, in *api.MyEntryUpload) (*api.MyEntryUploadReply, error) {
	u := m.Upload()
	switch in.Phase {
	case "BEGIN":
		return uploadBegin(ctx, u, p)
	case "PART":
		return uploadPart(ctx, u, p, in)
	default:
		return uploadAttach(ctx, m, p, in.Category)
	}
}

// uploadBegin 首传只返回已登记意图和命令号。
func uploadBegin(ctx context.Context, u data.UploadRepo, p data.UploadPlan) (*api.MyEntryUploadReply, error) {
	ticket, err := u.Begin(ctx, p)
	if err != nil {
		return nil, err
	}
	return &api.MyEntryUploadReply{UploadId: p.Command, CommandId: p.Command, Received: 0, State: ticket.State}, nil
}

// uploadPart 单块只回已接收块数，不返回临时路径。
func uploadPart(ctx context.Context, u data.UploadRepo, p data.UploadPlan, in *api.MyEntryUpload) (*api.MyEntryUploadReply, error) {
	n, err := u.Receive(ctx, data.UploadPart{Plan: p, Ordinal: in.Ordinal, Size: int64(len(in.Content)),
		Digest: in.PartDigest, Content: bytes.NewReader(in.Content)})
	if err != nil {
		return nil, err
	}
	return &api.MyEntryUploadReply{UploadId: p.Command, CommandId: p.Command, Received: int32(n), State: "RECEIVED"}, nil
}

// uploadAttach 合件后只回原件定位和实际版次。
func uploadAttach(ctx context.Context, m data.EntryMaterials, p data.UploadPlan, category string) (*api.MyEntryUploadReply, error) {
	asset, err := m.Attach(ctx, p, category)
	if err != nil {
		return nil, err
	}
	return &api.MyEntryUploadReply{UploadId: p.Command, CommandId: p.Command, State: "ATTACHED",
		AssetId: asset.ID, AssetEdition: asset.Edition}, nil
}

// selfUploadInput 只接受三个受控阶段和已知槽位。
func selfUploadInput(in *api.MyEntryUpload) bool {
	return selfUploadBase(in) && selfUploadFile(in) && selfUploadPhase(in)
}

// selfUploadBase 页面定位、请求号与槽位字段必须完整。
func selfUploadBase(in *api.MyEntryUpload) bool {
	if !entryRequest.MatchString(in.RequestId) || in.CaseId <= 0 || in.Revision <= 0 || in.Version <= 0 || in.Epoch <= 0 {
		return false
	}
	return in.Sequence > 0 && in.Edition >= 0 && in.Size > 0 && digestText(in.Digest) && selfCategory(in.Category)
}

// selfUploadFile 扩展名受控，分块内容与摘要只在 PART 阶段提供。
func selfUploadFile(in *api.MyEntryUpload) bool {
	if in.Extension != "png" && in.Extension != "jpg" && in.Extension != "jpeg" && in.Extension != "pdf" {
		return false
	}
	switch in.Phase {
	case "BEGIN", "ATTACH":
		return len(in.Content) == 0 && in.Ordinal == 0 && in.PartDigest == ""
	case "PART":
		return in.Ordinal > 0 && len(in.Content) > 0 && digestText(in.PartDigest)
	}
	return false
}

// selfUploadPhase 阶段限定在受控集合内，未知阶段拒绝。
func selfUploadPhase(in *api.MyEntryUpload) bool {
	return in.Phase == "BEGIN" || in.Phase == "PART" || in.Phase == "ATTACH"
}

// selfCategory 照片槽位与核验项一一对应。
func selfCategory(category string) bool {
	switch category {
	case "ID_FRONT", "ID_BACK", "ID_BOTH", "ID_INFO", "BANK_CARD", "ENTRY_FORM", "OTHER":
		return true
	}
	return false
}

// digest 三个阶段绑定相同的版本、格式、位置和完整文件指纹。
func (r selfUploadRun) digest(e data.SelfEntry) (string, error) {
	in := r.in
	return r.platform.selfIntent(e, []any{selfAssetCommand, in.RequestId, in.CaseId, in.Revision, in.Version, in.Epoch, in.Category, in.Sequence, in.Edition, in.Extension, in.Size, in.Digest})
}

// AnswerMyEntry 本人对代录内容确认或逐项报错，命令和证据同一次事务。
func (s *Platform) AnswerMyEntry(ctx context.Context, in *api.MyEntryAnswer) (*api.MyEntryAnswerReply, error) {
	return draftResult(personnelAction(ctx, func(ctx context.Context) (*api.MyEntryAnswerReply, error) {
		if s.auth == nil || s.Database == nil || s.Materials == nil {
			return nil, errSelfUnavailable()
		}
		if in == nil || !draftBody(ctx, in) || !selfAnswerInput(in) {
			return nil, roles.ErrInvalid
		}
		// 确认或报错都先按专用会话核验目的与本人身份。
		scope, err := s.auth.EntrySession(ctx, token(ctx), in.CaseId, in.Action)
		if err != nil {
			return nil, err
		}
		// 命令和证据写入共用同一企业锁与事务。
		out, err := selfAttempt(ctx, s.Database, func(ctx context.Context, tx *ent.Tx) (*api.MyEntryAnswerReply, error) {
			return s.submitAnswer(ctx, tx, scope, in)
		})
		if err != nil {
			return nil, err
		}
		return out, nil
	}))
}

// submitAnswer 锁内核对当前版本并复用原请求，确认或报错只落一次。
func (s *Platform) submitAnswer(ctx context.Context, tx *ent.Tx, scope identity.EntryScope, in *api.MyEntryAnswer) (*api.MyEntryAnswerReply, error) {
	if _, err := roles.LockPersonnel(ctx, tx, selfActor(scope), roles.AccountOperation{}); err != nil {
		return nil, err
	}
	// 当前本人单据重新核验后才查询命令。
	e, err := data.LoadSelfEntry(ctx, tx, scope, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	run := selfAnswerRun{platform: s, ctx: ctx, tx: tx, entry: e, in: in}
	return run.execute()
}

// selfAnswerRun 一次本人确认或报错在锁内事务的逐步执行。
type selfAnswerRun struct {
	platform *Platform
	ctx      context.Context
	tx       *ent.Tx
	entry    data.SelfEntry
	in       *api.MyEntryAnswer
}

// execute 先复用原请求，再核对版本并调用公共回应判定。
func (r selfAnswerRun) execute() (*api.MyEntryAnswerReply, error) {
	row, replay, err := r.command()
	if err != nil {
		return nil, err
	}
	if replay {
		return currentAnswerReply(r.ctx, r.tx, r.entry)
	}
	if err = r.checkVersion(); err != nil {
		return nil, err
	}
	if err = r.respond(); err != nil {
		return nil, err
	}
	return r.reply(row)
}

// command 同一请求号先回读已受理结论，避免重发再追加证据。
func (r selfAnswerRun) command() (*ent.HcmCommand, bool, error) {
	code := selfConfirmCommand
	if r.in.Action == "DISPUTE" {
		code = selfDisputeCommand
	}
	digest, err := r.platform.selfIntent(r.entry, r.intent())
	if err != nil {
		return nil, false, err
	}
	return selfCommand(r.ctx, r.tx, r.entry, selfCommandKey{Code: code, Request: r.in.RequestId, Digest: digest})
}

// checkVersion 新请求须匹配当前页面版本与填写代次。
func (r selfAnswerRun) checkVersion() error {
	t := r.entry.Form.Target
	if t.Revision != r.in.Revision || t.Version != r.in.Version || t.Epoch != r.in.Epoch {
		return errSelfVersion
	}
	return nil
}

// respond 代录证据要求命令结果引用原修订号，不改为页面版本。
func (r selfAnswerRun) respond() error {
	svc := ResponseService{Session: r.platform.auth, Port: SelfResponsePort{Materials: r.platform.Materials}}
	return svc.Respond(r.ctx, r.tx, SelfResponse{Target: r.entry.Form.Target, Token: token(r.ctx), Action: r.in.Action,
		Request: r.in.RequestId, Fields: r.in.Fields, Reason: r.in.Reason})
}

// reply 返回回应后的当前版本和状态。
func (r selfAnswerRun) reply(row *ent.HcmCommand) (*api.MyEntryAnswerReply, error) {
	docket, err := r.entry.AuditChange(r.ctx, r.tx, row)
	if err != nil {
		return nil, err
	}
	state := ""
	if r.in.Action == "DISPUTE" {
		state = "CHECK"
	}
	return &api.MyEntryAnswerReply{CaseId: docket.CaseID, Version: docket.Version, State: state}, nil
}

// currentAnswerReply 同一请求回读当前决定与版本，不再次写入证据。
func currentAnswerReply(ctx context.Context, tx *ent.Tx, e data.SelfEntry) (*api.MyEntryAnswerReply, error) {
	state, err := e.ProxyAnswer(ctx, tx)
	if err != nil {
		return nil, err
	}

	return &api.MyEntryAnswerReply{CaseId: e.Row.CaseID, Version: e.Form.Target.Version, State: state}, nil
}

// selfAnswerInput 确认不带字段，报错须写明原因。
func selfAnswerInput(in *api.MyEntryAnswer) bool {
	if !entryRequest.MatchString(in.RequestId) || in.CaseId <= 0 || in.Revision <= 0 || in.Version <= 0 || in.Epoch <= 0 {
		return false
	}
	if in.Action == "CONFIRM" {
		return len(in.Fields) == 0 && in.Reason == ""
	}
	if in.Action != "DISPUTE" || len(in.Fields) == 0 || len(in.Fields) > 10 {
		return false
	}
	// 有误必须写明受控说明并列出唯一项目。
	if _, ok := per.ProfileText(in.Reason, 500); !ok {
		return false
	}
	seen := map[string]bool{}
	for _, key := range in.Fields {
		if seen[key] || key == "" {
			return false
		}
		seen[key] = true
	}
	return true
}

// intent 说明与选中的字段共同受密钥保护，字段顺序不影响受理。
func (r selfAnswerRun) intent() []any {
	in := r.in
	fields := slices.Clone(in.Fields)
	slices.Sort(fields)
	reason, _ := per.ProfileText(in.Reason, 500)
	return []any{in.CaseId, in.Revision, in.Version, in.Epoch, in.Action, in.RequestId, fields, reason}
}

// selfAttempt0 只要求事务结果，不返回业务值。
func selfAttempt0(ctx context.Context, db *ent.Client, run func(context.Context, *ent.Tx) error) error {
	_, err := selfAttempt(ctx, db, func(ctx context.Context, tx *ent.Tx) (bool, error) {
		return true, run(ctx, tx)
	})
	return err
}

// selfRetry 仅供读取使用。确认整笔回滚的死锁或依赖变化最多重取两次，写入和上传不经此处。
func selfRetry[T any](ctx context.Context, db *ent.Client, run func(context.Context, *ent.Tx) (T, error)) (T, error) {
	for retry := 0; ; retry++ {
		out, attempt := selfOnce(ctx, db, run)
		if attempt.Err == nil || retry >= roles.RetryLimit || !attempt.Retryable() {
			return out, attempt.Err
		}
	}
}

// selfAttempt 统一事务结果与提交未知。
func selfAttempt[T any](ctx context.Context, db *ent.Client, run func(context.Context, *ent.Tx) (T, error)) (T, error) {
	out, attempt := selfOnce(ctx, db, run)
	return out, attempt.Err
}

// selfOnce 保留驱动分类和回滚结果，由调用方决定能否重取。
func selfOnce[T any](ctx context.Context, db *ent.Client, run func(context.Context, *ent.Tx) (T, error)) (T, roles.WorkAttempt) {
	var out T
	attempt := roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		// 本人入口自带企业、单据和版本定位，读写统一在系统视角下按显式条件过滤。
		v, err := run(viewer.NewSystemViewerContext(ctx), tx)
		out = v
		return err
	})
	return out, attempt
}

// projectSelfView 只输出白名单字段。
func projectSelfView(v SelfView) *api.MyEntryView {
	out := &api.MyEntryView{CaseId: v.Target.Case, Revision: v.Target.Revision, Version: v.Target.Version,
		Epoch: v.Target.Epoch, Stage: v.Stage, Message: v.Message, Next: v.Next, Actions: v.Actions, Staff: v.Staff,
		Allowed: v.Allowed, Values: v.Values, Reasons: v.Reasons, Confirm: v.Confirm}
	// 取消等终态不返回任何安排字段，避免零值对象泄露可读结构。
	if v.Offer != (SelfOffer{}) {
		out.Records, out.Handler, out.Mode, out.Cleared = v.Page.Records, &v.Page.Handler, &v.Page.Mode, clearedLabels(v.Page.Cleared)
		out.Materials, out.Hints, out.ProxyAt, out.AnswerState = v.Page.Materials, v.Page.Hints, v.Page.ProxyAt, v.Page.AnswerState
		out.Offer = &api.MyEntryOffer{Names: v.Page.Names, Company: v.Offer.Company, Store: int64(v.Offer.Store), Position: v.Offer.Position,
			Department: v.Offer.Department, Worksite: v.Offer.Worksite, Supervisor: v.Offer.Supervisor,
			Employment: v.Offer.Employment, Start: v.Offer.Start, PreviousStart: v.Offer.PreviousStart,
			ProbationEnd: v.Offer.ProbationEnd, NoProbation: v.Offer.NoProbation, Amount: v.Offer.Amount,
			Currency: v.Offer.Currency, Unit: v.Offer.Unit}
	}
	return out
}

// selfService 未装配正式会话、连接或密钥时全部停办。
func (s *Platform) selfService() (SelfService, error) {
	if s.auth == nil || s.Database == nil || s.Materials == nil {
		return SelfService{}, errSelfUnavailable()
	}
	return SelfService{Session: s.auth, Port: SelfPortImpl{Materials: s.Materials}, Rules: SelfProfileRules{Documents: s.EntryDocuments}}, nil
}

// selfActor 只由专用链接构造平台身份，绑定和代次均来自服务端。
func selfActor(k identity.EntryScope) roles.Actor {
	return roles.Actor{TenantID: k.Tenant, BookID: k.Book, UserID: k.User, MembershipID: k.Member, Epoch: k.Epoch}
}

// digestText 文件摘要固定六十四位小写十六进制。
func digestText(text string) bool {
	if len(text) != 64 {
		return false
	}
	_, err := hex.DecodeString(text)
	return err == nil && strings.ToLower(text) == text
}
