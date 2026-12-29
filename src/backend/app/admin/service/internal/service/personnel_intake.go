// 正式导入只接收文件、原上传号和选择凭据，核验事实全部来自服务端。
package service

import (
	"bytes"
	"context"
	"errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
	"google.golang.org/protobuf/proto"
	"time"
)

// TemplateIntake 从双签模板预发本册登记号。
func (s *Platform) TemplateIntake(ctx context.Context, in *api.IntakeRequest) (*api.IntakeReply, error) {
	return rosterCall(ctx, s, in, func(a directory.SelfAccess) (*api.IntakeReply, error) {
		if in.OptionsOnly {
			return a.IntakeOptions(ctx)
		}
		return a.HireTemplate(ctx, in)
	})
}

// intakeCall 锁内重新取得原收件来源和模板。
func (s *Platform) intakeCall(ctx context.Context, in *api.IntakeRequest, step string) (*api.IntakeReply, error) {
	return rosterCall(ctx, s, in, func(a directory.SelfAccess) (*api.IntakeReply, error) {
		if s.Materials == nil {
			return nil, roles.ErrForbidden
		}
		j, err := a.NewIntake(ctx, in, s.Materials(int64(a.User.TenantID)), step == "begin")
		if err != nil {
			return nil, err
		}
		// 收件和预检都只使用当前激活的模板。
		return intakeStep(viewer.WithMember(ctx, a.User.UserID, a.User.TenantID), j, in, step)
	})
}

// intakeStep 已确认身份后分流唯一业务动作。
func intakeStep(ctx context.Context, j directory.IntakeJob, in *api.IntakeRequest, step string) (*api.IntakeReply, error) {
	if len(in.VerifiedNewRegistrations) > 0 && step != "preview" && step != "confirm" {
		return nil, roles.ErrInvalid
	}
	// 上传阶段只接收原件，逐人核实在预检和确认阶段重查。
	switch step {
	case "begin":
		t, e := j.Repo.Begin(ctx, j.Intake.Upload)
		return &api.IntakeReply{State: t.State, FirstAt: proto.String(t.First.UTC().Format(time.RFC3339Nano)), Deadline: proto.String(t.Deadline.UTC().Format(time.RFC3339Nano))}, e
	case "part":
		return intakePart(ctx, j, in)
	case "confirm":
		return confirmIntake(ctx, j, in)
	case "preview":
		return intakePreview(ctx, j, in.VerifiedNewRegistrations)
	}
	return nil, roles.ErrForbidden
}

// intakePart 按上传协议校验块序、长度、摘要和重复传输。
func intakePart(ctx context.Context, j directory.IntakeJob, in *api.IntakeRequest) (*api.IntakeReply, error) {
	p := data.UploadPart{Plan: j.Intake.Upload, Ordinal: in.Ordinal, Size: int64(len(in.Content)), Digest: in.Digest, Content: bytes.NewReader(in.Content)}
	n, err := j.Repo.Receive(ctx, p)
	return &api.IntakeReply{State: "RECEIVED", Received: int32(n)}, err
}

// BeginIntake 先登记首传。
func (s *Platform) BeginIntake(ctx context.Context, in *api.IntakeRequest) (*api.IntakeReply, error) {
	return s.intakeCall(ctx, in, "begin")
}

// PartIntake 只处理一个有界分块。
func (s *Platform) PartIntake(ctx context.Context, in *api.IntakeRequest) (*api.IntakeReply, error) {
	return s.intakeCall(ctx, in, "part")
}

// PreviewIntake 本次预检只产生限时报告，不开户或办单。
func (s *Platform) PreviewIntake(ctx context.Context, in *api.IntakeRequest) (*api.IntakeReply, error) {
	return s.intakeCall(ctx, in, "preview")
}

// ConfirmIntake 逐组重读原件。
func (s *Platform) ConfirmIntake(ctx context.Context, in *api.IntakeRequest) (*api.IntakeReply, error) {
	return s.intakeCall(ctx, in, "confirm")
}

// intakeBook 只以原始登记作新人主体，登录账号缺少核实依据不能采用。
func intakeBook(j directory.IntakeJob, verified []string) HireWorkbook {
	b := HireWorkbook{Repo: j.Repo, Intake: j.Intake}
	b.Inspect = func(ctx context.Context, tx *ent.Tx, rows []perfile.Row) (HireIndex, map[int]directory.ImportPermit, error) {
		e, err := j.IntakeEvidence(ctx, tx, rows)
		x := HireIndex{Index: e.Index, Matches: map[int]HireMatch{}}
		if err == nil {
			err = x.intakeMatches(rows, verified)
		}
		if err == nil {
			err = x.intakeSuspects(ctx, tx, j, rows)
		}
		return x, e.Permits, err
	}
	return b
}

// intakeMatches 经办只标注本人核为新人的登记号，凭据及所属原行从锁内实际登记获取。
func (x HireIndex) intakeMatches(rows []perfile.Row, verified []string) error {
	pending := map[string]bool{}
	for _, key := range verified {
		if key == "" || pending[key] {
			return roles.ErrInvalid
		}
		pending[key] = true
	}
	// 既有账号、指回旧号、归属不清或其他批次的登记均不得改作新人。
	for _, v := range rows {
		f, r := x.Index.Facts[v.Line], x.Index.Reviews[v.Line]
		m := HireMatch{Registration: f.RegKey, Subject: f.Subject, Decision: "NEW", Login: v.Values["登录账号"]}
		if pending[f.RegKey] && r.Checked && !r.VerifyPerson && r.RegistrationID > 0 && f.Subject == directory.EntrySubject(x.Index.Tenant, f.RegKey) {
			m.Verified = r.RegistrationID
			delete(pending, f.RegKey)
		}
		x.Matches[v.Line] = m
	}
	if len(pending) > 0 {
		return roles.ErrInvalid
	}
	return nil
}

// intakeEstimate 只在预检试算编制，正式发单不计为预留。
func intakeEstimate(j directory.IntakeJob, verified []string) HireWorkbook {
	// 核实后的试算重读同一原件，不重复登记首传报告或延长其期限。
	book := intakeBook(j, verified)
	book.display = true
	inspect := book.Inspect
	book.Inspect = func(ctx context.Context, tx *ent.Tx, rows []perfile.Row) (HireIndex, map[int]directory.ImportPermit, error) {
		index, permits, err := inspect(ctx, tx, rows)
		if err == nil {
			err = index.previewSeats(ctx, tx, j, rows)
		}
		return index, permits, err
	}
	return book
}

// intakePreview 原件结构错误和行错误都只用安全字典，拒绝显示原始资料。
func intakePreview(ctx context.Context, j directory.IntakeJob, verified []string) (*api.IntakeReply, error) {
	p, _, err := intakeEstimate(j, verified).review(ctx, len(verified) == 0)
	var issue interface{ Report() []byte }
	if err != nil {
		if errors.As(err, &issue) && j.DownloadIssues(ctx) == nil {
			return &api.IntakeReply{State: "FAILED", Content: issue.Report()}, nil
		}
		return nil, err
	}
	out := &api.IntakeReply{State: "CHECKED", Snapshot: p.Snapshot(), FirstAt: proto.String(p.first.UTC().Format(time.RFC3339Nano)), Deadline: proto.String(p.deadline.UTC().Format(time.RFC3339Nano))}
	out.Lines = p.intakeLines()
	// 无下载权只可读预检去向。
	if j.DownloadIssues(ctx) == nil {
		out.Content = p.Report()
		out.Issues = p.pageIssues()
	}
	return out, nil
}

// pageIssues 只有允许读取问题报告时才投影同版行列。
func (p HirePreview) pageIssues() []*api.IntakeIssue {
	var out []*api.IntakeIssue
	for _, i := range p.plan.Problems() {
		out = append(out, &api.IntakeIssue{Row: int32(i.Row), Column: int32(i.Column), Problem: i.Problem, Fix: i.Fix})
	}
	return out
}
