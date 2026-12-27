// 本人专用入口只核登录令牌、单据和当前版本，不复用选账、角色或人员编号。
package service

import (
	"bytes"
	"context"
	"errors"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	api "go-wind-admin/api/gen/go/admin/service/v1"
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
		view, err := selfAttempt(ctx, s.Database, func(ctx context.Context, tx *ent.Tx) (SelfView, error) {
			return svc.Read(ctx, tx, token(ctx), q.CaseId)
		})
		if err != nil {
			return nil, err
		}
		return projectSelfView(view), nil
	}))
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
		svc, err := s.selfService()
		if err != nil {
			return nil, err
		}
		if in == nil || !draftBody(ctx, in) || !selfChangeInput(in, declare) {
			return nil, roles.ErrInvalid
		}
		out, err := selfAttempt(ctx, s.Database, func(ctx context.Context, tx *ent.Tx) (*api.MyEntryReceipt, error) {
			return s.submitSelf(ctx, tx, svc, in, declare)
		})
		if err != nil {
			return nil, err
		}
		return out, nil
	}))
}

// submitSelf 在本人锁内新建或复用命令，再次核对目标版本后转交公共流程。
func (s *Platform) submitSelf(ctx context.Context, tx *ent.Tx, svc SelfService, in *api.MyEntryChange, declare bool) (*api.MyEntryReceipt, error) {
	action := "SAVE"
	if declare {
		action = "SUBMIT"
	}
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
	code := selfSaveCommand
	if declare {
		code = selfSubmitCommand
	}
	digest := selfDigest(in, action)
	// 同一请求号先回读已受理结果，断网重试不能因版本已推进而误判冲突。
	row, replay, err := selfCommand(ctx, tx, e, code, in.RequestId, digest)
	if err != nil {
		return nil, err
	}
	if reply, done, err := selfReplay(ctx, tx, e, row, replay, digest); done || err != nil {
		return reply, err
	}
	// 新请求才核对页面版本，旧页面不能覆盖已推进的填写稿。
	if e.Form.Target.Revision != in.Revision || e.Form.Target.Version != in.Version || e.Form.Target.Epoch != in.Epoch {
		return nil, errSelfVersion
	}
	q := SelfInput{Token: token(ctx), Target: e.Form.Target, Action: action, Request: in.RequestId, Mask: in.Mask,
		Values: in.Values, Confirm: in.Confirm, Truth: in.Truth}
	if declare && e.Form.Stage == "SUPPLEMENT" {
		q.Action = "SUPPLEMENT"
	}
	if err = svc.Change(ctx, tx, q); err != nil {
		return nil, err
	}
	docket, err := tx.HcmPerDocket.Get(ctx, e.Row.ID)
	if err != nil {
		return nil, err
	}
	if err = row.Update().SetResultRef(fmt.Sprint(docket.Version)).Exec(ctx); err != nil {
		return nil, err
	}
	return &api.MyEntryReceipt{CaseId: docket.CaseID, Version: docket.Version, Stage: docket.Stage}, nil
}

// selfReplay 相同请求号只回执当前版本，不能再次执行原写入。
func selfReplay(ctx context.Context, tx *ent.Tx, e data.SelfEntry, row *ent.HcmCommand, replay bool, digest string) (*api.MyEntryReceipt, bool, error) {
	if !replay {
		return nil, false, nil
	}
	if row.RequestDigest != digest || row.ResultRef == "" {
		return nil, true, errSelfVersion
	}
	docket, err := tx.HcmPerDocket.Get(ctx, e.Row.ID)
	if err != nil {
		return nil, true, err
	}
	return &api.MyEntryReceipt{CaseId: docket.CaseID, Version: docket.Version, Stage: docket.Stage}, true, nil
}

// selfCommand 请求号唯一，对象和摘要不符时拒绝复用。
func selfCommand(ctx context.Context, tx *ent.Tx, e data.SelfEntry, code, request, digest string) (*ent.HcmCommand, bool, error) {
	row, err := tx.HcmCommand.Query().Where(hcmcommand.TenantID(e.Row.TenantID), hcmcommand.BookID(e.Row.BookID),
		hcmcommand.ActorKey(e.Subject()), hcmcommand.ActionCode(code), hcmcommand.RequestKey(request)).Only(ctx)
	if err == nil {
		if row.ObjectKey != fmt.Sprintf("case:%d", e.Row.CaseID) || row.Outcome != "COMPLETED" || row.RequestDigest != digest {
			return nil, false, roles.ErrConflict
		}
		return row, true, nil
	}
	if !ent.IsNotFound(err) {
		return nil, false, err
	}
	obj := fmt.Sprintf("case:%d", e.Row.CaseID)
	row, err = tx.HcmCommand.Create().SetTenantID(e.Row.TenantID).SetBookID(e.Row.BookID).SetActorKey(e.Subject()).
		SetActionCode(code).SetObjectKey(obj).SetRequestKey(request).SetRequestDigest(digest).
		SetTraceID(fmt.Sprintf("%x", rand.Text())).SetOutcome("COMPLETED").SetResultRef(fmt.Sprint(e.Row.RevisionID)).Save(ctx)
	return row, false, err
}

// selfDigest 摘要定位、掩码及变更值，命令只存摘要不存资料原文。
func selfDigest(in *api.MyEntryChange, action string) string {
	raw, _ := json.Marshal([]any{in.CaseId, in.Revision, in.Version, in.Epoch, action, in.RequestId, in.Mask, hashMap(in.Values), hashMap(in.Confirm), in.Truth})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// hashMap 对映射做规范化摘要，同键异值不能复用原受理结果。
func hashMap[T any](values map[string]T) string {
	if values == nil {
		return ""
	}
	raw, _ := json.Marshal(values)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// selfChangeInput 只接受当前页面的完整定位和最小变更集合。
func selfChangeInput(in *api.MyEntryChange, declare bool) bool {
	if !entryRequest.MatchString(in.RequestId) || in.CaseId <= 0 || in.Revision <= 0 || in.Version <= 0 || in.Epoch <= 0 {
		return false
	}
	if in.Action != "" || len(in.Mask) != len(in.Values) || len(in.Mask) > 32 {
		return false
	}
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
		if in == nil || !draftBody(ctx, in) || !selfUploadInput(in) {
			return nil, roles.ErrInvalid
		}
		ctx = viewer.NewSystemViewerContext(ctx)
		scope, err := s.auth.EntrySession(ctx, token(ctx), in.CaseId, "UPLOAD")
		if err != nil {
			return nil, err
		}
		e, err := s.selfTarget(ctx, scope, in.Revision, in.Version, in.Epoch)
		if err != nil {
			return nil, err
		}
		if in.Phase == "BEGIN" && in.Edition != e.NextEdition(in.Category, in.Sequence) {
			return nil, roles.ErrConflict
		}
		store := s.Materials(e.Row.TenantID)
		if store.DB == nil || store.Keys == nil {
			return nil, errSelfUnavailable()
		}
		cmd, err := selfAttempt(ctx, s.Database, func(ctx context.Context, tx *ent.Tx) (*ent.HcmCommand, error) {
			if _, err := roles.LockPersonnel(ctx, tx, selfActor(scope), roles.AccountOperation{}); err != nil {
				return nil, err
			}
			row, _, err := selfCommand(ctx, tx, e, selfAssetCommand, in.RequestId, selfUploadDigest(in))
			return row, err
		})
		if err != nil {
			return nil, err
		}
		store.Session = selfActor(scope)
		m := data.EntryMaterials{Store: store, Command: cmd.ID,
			Write: data.SelfWrite{Session: scope, Target: e.Form.Target, At: time.Now().UTC(), Store: store}}
		p := data.UploadPlan{Tenant: e.Row.TenantID, Book: e.Row.BookID, Case: e.Row.CaseID, Member: int64(scope.Member),
			Binding: scope.Binding, Actor: e.Subject(), Command: cmd.ID, Target: m.UploadTarget(), Category: in.Category,
			Sequence: in.Sequence, Edition: in.Edition, Extension: in.Extension, Size: in.Size, Digest: in.Digest}
		return projectUpload(ctx, m, p, in)
	}))
}

// selfTarget 重新读取本单并核对页面版本，取消或换版后拒绝。
func (s *Platform) selfTarget(ctx context.Context, scope identity.EntryScope, revision, version, epoch int64) (data.SelfEntry, error) {
	e, err := selfAttempt(ctx, s.Database, func(ctx context.Context, tx *ent.Tx) (data.SelfEntry, error) {
		return data.LoadSelfEntry(ctx, tx, scope, time.Now().UTC())
	})
	if err != nil {
		return data.SelfEntry{}, err
	}
	if e.Form.Target.Revision != revision || e.Form.Target.Version != version || e.Form.Target.Epoch != epoch {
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
		ticket, err := u.Begin(ctx, p)
		if err != nil {
			return nil, err
		}
		return &api.MyEntryUploadReply{UploadId: p.Command, CommandId: p.Command, Received: 0, State: ticket.State}, nil
	case "PART":
		n, err := u.Receive(ctx, data.UploadPart{Plan: p, Ordinal: in.Ordinal, Size: int64(len(in.Content)),
			Digest: in.PartDigest, Content: bytes.NewReader(in.Content)})
		if err != nil {
			return nil, err
		}
		return &api.MyEntryUploadReply{UploadId: p.Command, CommandId: p.Command, Received: int32(n), State: "RECEIVED"}, nil
	default:
		asset, err := m.Attach(ctx, p, in.Category)
		if err != nil {
			return nil, err
		}
		return &api.MyEntryUploadReply{UploadId: p.Command, CommandId: p.Command, State: "ATTACHED",
			AssetId: asset.ID, AssetEdition: asset.Edition}, nil
	}
}

// selfUploadInput 只接受三个受控阶段和已知槽位。
func selfUploadInput(in *api.MyEntryUpload) bool {
	if !entryRequest.MatchString(in.RequestId) || in.CaseId <= 0 || in.Revision <= 0 || in.Version <= 0 || in.Epoch <= 0 {
		return false
	}
	if in.Sequence <= 0 || in.Edition <= 0 || in.Size <= 0 || !digestText(in.Digest) || !selfCategory(in.Category) {
		return false
	}
	if in.Extension != "png" && in.Extension != "jpg" && in.Extension != "jpeg" {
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

// selfCategory 照片槽位与核验项一一对应。
func selfCategory(category string) bool {
	switch category {
	case "ID_FRONT", "ID_BACK", "ID_BOTH", "ID_INFO", "BANK_CARD":
		return true
	}
	return false
}

// selfUploadDigest 上传意图只摘要槽位和文件指纹。
func selfUploadDigest(in *api.MyEntryUpload) string {
	raw, _ := json.Marshal([]any{in.CaseId, in.Revision, in.Category, in.Sequence, in.Edition, in.Size, in.Digest})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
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
		scope, err := s.auth.EntrySession(ctx, token(ctx), in.CaseId, in.Action)
		if err != nil {
			return nil, err
		}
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
	e, err := data.LoadSelfEntry(ctx, tx, scope, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	code := selfConfirmCommand
	if in.Action == "DISPUTE" {
		code = selfDisputeCommand
	}
	digest := selfAnswerDigest(in)
	// 同一请求号先回读已受理结论，避免重发再追加证据。
	_, replay, err := selfCommand(ctx, tx, e, code, in.RequestId, digest)
	if err != nil {
		return nil, err
	}
	if replay {
		return currentAnswerReply(ctx, tx, e, in.Action)
	}
	// 新请求须匹配当前页面版本与填写代次。
	if e.Form.Target.Revision != in.Revision || e.Form.Target.Version != in.Version || e.Form.Target.Epoch != in.Epoch {
		return nil, errSelfVersion
	}
	// 代录证据要求命令结果引用原修订号，不改为页面版本。
	svc := ResponseService{Session: s.auth, Port: SelfResponsePort{Materials: s.Materials}}
	if err = svc.Respond(ctx, tx, SelfResponse{Target: e.Form.Target, Token: token(ctx), Action: in.Action,
		Request: in.RequestId, Fields: in.Fields, Reason: in.Reason}); err != nil {
		return nil, err
	}
	docket, err := tx.HcmPerDocket.Get(ctx, e.Row.ID)
	if err != nil {
		return nil, err
	}
	state := ""
	if in.Action == "DISPUTE" {
		state = "CHECK"
	}
	return &api.MyEntryAnswerReply{CaseId: docket.CaseID, Version: docket.Version, State: state}, nil
}

// currentAnswerReply 同一请求回读当前决定与版本，不再次写入证据。
func currentAnswerReply(ctx context.Context, tx *ent.Tx, e data.SelfEntry, action string) (*api.MyEntryAnswerReply, error) {
	state, err := e.ProxyAnswer(ctx, tx)
	if err != nil {
		return nil, err
	}
	if action == "CONFIRM" {
		state = ""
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

// selfAnswerDigest 只摘要定位、动作和字段集合。
func selfAnswerDigest(in *api.MyEntryAnswer) string {
	sum := sha256.Sum256([]byte(in.Reason))
	raw, _ := json.Marshal([]any{in.CaseId, in.Revision, in.Version, in.Epoch, in.Action, in.RequestId, in.Fields, hex.EncodeToString(sum[:])})
	out := sha256.Sum256(raw)
	return hex.EncodeToString(out[:])
}

// selfAttempt0 只要求事务结果，不返回业务值。
func selfAttempt0(ctx context.Context, db *ent.Client, run func(context.Context, *ent.Tx) error) error {
	_, err := selfAttempt(ctx, db, func(ctx context.Context, tx *ent.Tx) (bool, error) {
		return true, run(ctx, tx)
	})
	return err
}

// selfAttempt 统一事务结果与提交未知。
func selfAttempt[T any](ctx context.Context, db *ent.Client, run func(context.Context, *ent.Tx) (T, error)) (T, error) {
	var out T
	attempt := roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		// 本人入口自带企业、单据和版本定位，读写统一在系统视角下按显式条件过滤。
		v, err := run(viewer.NewSystemViewerContext(ctx), tx)
		out = v
		return err
	})
	if attempt.Err != nil {
		return out, attempt.Err
	}
	return out, nil
}

// projectSelfView 只输出白名单字段。
func projectSelfView(v SelfView) *api.MyEntryView {
	out := &api.MyEntryView{CaseId: v.Target.Case, Revision: v.Target.Revision, Version: v.Target.Version,
		Epoch: v.Target.Epoch, Stage: v.Stage, Message: v.Message, Next: v.Next, Actions: v.Actions, Staff: v.Staff,
		Allowed: v.Allowed, Values: v.Values, Reasons: v.Reasons, Confirm: v.Confirm}
	// 取消等终态不返回任何安排字段，避免零值对象泄露可读结构。
	if v.Offer != (SelfOffer{}) {
		out.Offer = &api.MyEntryOffer{Company: v.Offer.Company, Store: int64(v.Offer.Store), Position: v.Offer.Position,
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
	return SelfService{Session: s.auth, Port: SelfPortImpl{Materials: s.Materials}, Rules: SelfProfileRules{}}, nil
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
