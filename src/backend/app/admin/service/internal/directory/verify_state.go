// 核验现况只在已锁原单内装配，service 只做展示投影，不在这里另写一套判定。
package directory

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	review "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// VerifyOwner 已核的实际办理身份。授权摘要由上层按本次动作补齐，不从库内推断。
type VerifyOwner struct {
	Member    int64  // 当前成员
	Binding   int64  // 当前绑定
	Epoch     int64  // 当前账号代次
	Actor     string // 实际自然人
	Principal string // 被代理人
}

// VerifyConclusion 一项已落库的人工结论，作废行不参与。
type VerifyConclusion struct {
	Carried    bool      // 同一原单换稿时沿用的已通过结论
	Item       string    // 核验项目键
	Generation int32     // 结论代次
	Pass       bool      // 通过或退回
	Proof      int64     // 本次核看的证据编号
	PhotoState string    // 照片项独立结论，包括证件是否已过期
	Verdict    string    // 原始识别或人工结论，已过期通过不得改写为未过期
	State      string    // 当前结论的受理状态
	Epoch      int64     // 核看时的经办代次
	Actor      string    // 实际核看人
	Principal  string    // 被代理自然人
	Member     int64     // 核看成员
	Binding    int64     // 核看绑定
	At         time.Time // 结论时刻
}

// VerifyPerson 本人意见与当面核对证据，只保留受控字段。
type VerifyPerson struct {
	Response     string           // 当前本人或当面结论
	Reported     map[string]int64 // 未结异议原版
	Disputed     []string         // 本次异议项目
	Accepted     int64            // 本人认可的资料版
	Proof        int64            // 当面核对证据编号
	WitnessItems map[string]int32 // 当面核对的实际项目及代次
}

// VerifyState 只含核验前提与结论，不含工资、编制、查重内部意见和审批结论。
type VerifyState struct {
	Reopened         bool               // 资料未变的受控重开，来源仍为本人填写
	Case             int64              // 原单
	Revision         int64              // 当前修订
	Epoch            int64              // 填写代次
	Stage            string             // 当前办理阶段
	Mode             string             // 本人或代录
	Version          int64              // 资料版本
	Start            string             // 入职日
	Owner            VerifyOwner        // 本次办理身份
	ReturnFields     map[string]bool    // 当版可由本人补交的核验项
	Generations      map[string]int32   // 逐项有效代次
	Results          []VerifyConclusion // 逐项已落库结论
	Person           VerifyPerson       // 本人意见与当面证据
	LoginUnavailable bool               // 本人当前无法登录
	Registration     bool               // 本单有入职登记表
	Materials        bool               // 本单有其他材料
	DuplicateClear   bool               // 已排除同名或重复冲突
}

// ReadVerifyState 持锁读原单、逐项结论和本人证据；同名结论沿用审批工作台的同一条判定。
func (x *VerifyWork) ReadVerifyState(ctx context.Context) (VerifyState, error) {
	if ctx == nil || x == nil || x.t == nil || x.Doc == nil || x.Doc.Kind != "ENTRY" || x.Doc.EffectiveOn == nil {
		return VerifyState{}, roles.ErrInvalid
	}
	form, err := data.EntryFormForDocket(ctx, x.t.Tx, x.Doc, x.t.Now)
	if err != nil {
		return VerifyState{}, err
	}
	s, err := x.stateBase(form)
	if err != nil {
		return VerifyState{}, err
	}
	// 已交的登记表和材料才纳入必核项，不按页面勾选扩张。
	s.Registration, s.Materials = form.Content.Fields["registration"].Ref > 0, form.Content.Fields["materials"].Ref > 0
	x.fillEditions(&s, form)
	return s, x.fillPerson(ctx, &s)
}

// stateBase 阶段、办理人、登录前提和同名结论一次装配，缺任一项即停。
func (x *VerifyWork) stateBase(form data.EntryForm) (VerifyState, error) {
	d := x.Doc
	s := VerifyState{Case: d.CaseID, Revision: d.RevisionID, Epoch: d.FillEpoch, Stage: d.Stage, Mode: d.FillMode,
		Version: d.Version, Start: d.EffectiveOn.Format(time.DateOnly), Generations: map[string]int32{},
		Owner: VerifyOwner{Member: d.OwnerMember, Binding: d.OwnerBindingID, Epoch: d.OwnerEpoch, Actor: x.Actor.PersonKey}}
	// 登录状态只作提示，无权代替 HR 的当面无法登录声明。
	var err error
	if s.Reopened, err = perstore.ReopenedEntry(x.t.ctx, x.t.Tx, d); err != nil {
		return VerifyState{}, err
	}
	if s.DuplicateClear, err = x.duplicatesClear(); err != nil {
		return VerifyState{}, err
	}
	return s, x.fillConclusions(x.t.ctx, &s, form.Content)
}

// duplicatesClear 同名与重复结论只认整组候选均已核实为异人。
func (x *VerifyWork) duplicatesClear() (bool, error) {
	err := x.t.namesReady()
	if err == nil {
		return true, nil
	}
	if errors.Is(err, ErrConflict) || errors.Is(err, flow.ErrConflict) {
		return false, nil
	}
	return false, err
}

// fillConclusions 取每项最高代的当前结论，作废行不参与。
func (x *VerifyWork) fillConclusions(ctx context.Context, s *VerifyState, form data.FormContent) error {
	d := x.Doc
	rows, err := x.t.Tx.HcmPerReview.Query().Where(review.TenantID(d.TenantID), review.BookID(d.BookID),
		review.RevisionID(d.RevisionID), review.Kind("FIELD"), review.StateNEQ("INVALID")).All(ctx)
	if err != nil {
		return err
	}
	// 同一项只保留最高代，低代结论不覆盖新代。
	for _, row := range rows {
		if !data.CurrentEntryReviewer(d, row) || row.Generation <= 0 || s.Generations[row.ObjectKey] >= row.Generation {
			continue
		}
		item := conclusion(row)
		item.Carried = form.CarriedReview(row)
		item.Epoch = d.OwnerEpoch
		s.Results = append(s.Results, item)
		s.Generations[row.ObjectKey] = row.Generation
	}
	return nil
}

// conclusion 只复制结论和实际核看人，说明与识别读数留给服务端按权限解封。
func conclusion(row *ent.HcmPerReview) VerifyConclusion {
	at, principal, proof := time.Time{}, "", int64(0)
	if row.DecidedAt != nil {
		at = *row.DecidedAt
	}
	if row.PrincipalKey != nil {
		principal = *row.PrincipalKey
	}
	if row.ProofID != nil {
		proof = *row.ProofID
	}
	pass := row.State == "PASSED" || row.State == "PASS" || row.Verdict != nil && *row.Verdict == "CONFIRMED"
	return VerifyConclusion{Item: row.ObjectKey, Generation: row.Generation, Pass: pass, Proof: proof,
		PhotoState: valueOf(row.PhotoState), Verdict: valueOf(row.Verdict), State: row.State, Actor: row.ActorKey, Principal: principal,
		Member: int64(row.MemberID), Binding: row.BindingID, At: at}
}

// fillEditions 未出结论的项从资料代次取当前代，缺来源按第一代。
func (x *VerifyWork) fillEditions(s *VerifyState, form data.EntryForm) {
	s.ReturnFields = map[string]bool{}
	for _, key := range per.EntryReviewItems(s.Registration, s.Materials) {
		s.ReturnFields[key] = form.CanReturnItem(key)
		if _, ok := s.Generations[key]; !ok {
			s.Generations[key] = entryGeneration(form, key)
		}
	}
}

// entryGeneration 照片项按第 3 批比对代次，其余按字段实际写入版次。
func entryGeneration(form data.EntryForm, key string) int32 {
	if field, ok := verifyPhotoField(key); ok {
		if c, exists := form.Content.Comparisons[field]; exists && c.Generation > 0 {
			return c.Generation
		}
	}
	return form.Content.ReviewGeneration(key)
}

// verifyPhotoField 只把有照片依据的核验项映射到第 3 批的比对代次。
func verifyPhotoField(key string) (per.PhotoField, bool) {
	// 七项有照片依据，其余项按字段版次取代。
	switch key {
	case "name":
		return per.IDName, true
	case "identity.kind":
		return per.IDType, true
	case "identity.number":
		return per.IDNumber, true
	case "identity.expiry":
		return per.IDExpiry, true
	// 开户行、卡号和持卡人共用同一张卡照依据。
	case "bank.name":
		return per.CardBank, true
	case "bank.number":
		return per.CardNumber, true
	case "bank.holder":
		return per.CardHolder, true
	default:
		return "", false
	}
}

// proxyBasis 与受控证据的序列化格式一致，只取动作、表单摘要和实际核对项。
type proxyBasis struct {
	Record   per.ProxyRecord  // 当次处理后的代录结论
	Form     string           // 表单内容与版本的摘要
	Kind     string           // 本次处理动作
	Checked  []string         // 当面核对的实际项目
	Edition  int64            // 证据顺序
	Reported map[string]int64 // 本人报错时的字段版本
}

// fillPerson 本人意见和当面证据只认当前修订最后一份有效代录依据。
func (x *VerifyWork) fillPerson(ctx context.Context, s *VerifyState) error {
	if s.Mode == "SELF" && !s.Reopened {
		return x.sharedPerson(ctx, s)
	}
	rec, err := perstore.ProxyReview(ctx, x.t.Tx, x.Doc)
	if errors.Is(err, flow.ErrConflict) {
		// 非代录、证据缺失或资料版已变时没有本人结论，按未确认处理。
		return nil
	}
	if err != nil {
		return err
	}
	// 本人尚未确认时只记状态，不产生意见。
	if rec.Response == "UNCONFIRMED" {
		s.Person.Response = rec.Response
		return nil
	}
	// 已确认或异议都落到当前修订的代录凭据。
	row, err := x.proxyEvidence(ctx)
	if err != nil {
		return err
	}
	s.Person = personState(rec, row, s)
	return nil
}

// personState 只按最后一次本人结论填字段，异议项只在本次异议时保留。
func personState(rec per.ProxyRecord, row proxyRow, s *VerifyState) VerifyPerson {
	out := VerifyPerson{Response: rec.Response, Proof: row.ID, WitnessItems: map[string]int32{}}
	switch {
	case row.Kind == "DISPUTE" || row.Kind == "UPHOLD" || row.Kind == "REOPEN" || row.Kind == "EDIT":
		out.Disputed, out.Reported = row.Checked, row.Reported
	case rec.Response == "CONFIRMED":
		out.Accepted = s.Version
	case rec.Response == "WITNESSED":
		// 当面核对只认可实际勾选的项目及其当时代次。
		for _, key := range row.Checked {
			out.WitnessItems[key] = s.Generations[key]
		}
	}
	return out
}

// proxyEvidence 读取最后一份代录证据的受控依据，只取动作和实际核对项。
func (x *VerifyWork) proxyEvidence(ctx context.Context) (proxyRow, error) {
	d := x.Doc
	row, err := x.t.Tx.HcmPerEvidence.Query().Where(ev.TenantID(d.TenantID), ev.BookID(d.BookID),
		ev.RevisionID(d.RevisionID), ev.EventKey("ENTRY_PROXY")).Order(ent.Desc(ev.FieldEdition)).First(ctx)
	if err != nil {
		return proxyRow{}, err
	}
	var basis proxyBasis
	if json.Unmarshal(row.Basis, &basis) != nil || basis.Edition != row.Edition || basis.Edition <= 0 || basis.Record.Subject != d.SubjectKey {
		return proxyRow{}, roles.ErrConflict
	}
	return proxyRow{ID: row.ID, proxyBasis: basis}, nil
}

// proxyRow 只带证据编号和已解出的受控依据。
type proxyRow struct {
	ID int64 // 证据编号
	proxyBasis
}

// sharedPerson 本人重认后即不再展示历史异议，说明引用只核有效性不向客户端返回。
func (x *VerifyWork) sharedPerson(ctx context.Context, s *VerifyState) error {
	if s.Stage != "SUPPLEMENT" {
		return nil
	}
	v, err := data.SharedDispute(ctx, x.t.Tx, x.Doc)
	if err != nil || v.State == "" {
		return err
	}
	if v.ReasonRef <= 0 || len(v.Fields) == 0 {
		return roles.ErrConflict
	}
	// 复用核验状态展示，不把本人说明带进结果。
	s.Person.Disputed = v.Fields
	switch v.State {
	case "CHECK":
		s.Person.Response = "DISPUTED"
	case "ACCEPT":
		s.Person.Response = "UPHELD"
	default:
		return roles.ErrConflict
	}
	return nil
}
