// 原号核对的发单正文与证明分开密封，核对人无权读取工资。
package directory

import (
	"context"
	"encoding/json"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"google.golang.org/protobuf/proto"
)

// sealOriginal 同一案保留独立的核对说明和发单原文。
func (x *oldStaffCase) sealOriginal(q *api.OldStaffPreparation) error {
	if err := x.sealNote(q.Note); err != nil {
		return err
	}
	raw, err := json.Marshal(q.Issue)
	if err != nil {
		return err
	}
	defer clear(raw)
	ref, err := x.Materials.Write(x.ctx, x.tx, data.SecretWrite{Use: x.use("old-staff/offer"), Item: "OFFER", Plain: raw})
	x.form.Offer = ref.ID
	return err
}

// OriginalIssue 只在经办仍有办理权且已出核对结论时回填。
func (a OldStaffAccess) OriginalIssue(ctx context.Context, q *api.OldStaffView) (*api.OldStaffReply, error) {
	return oldStaffWork(ctx, a, func(s *oldStaffSession) (*api.OldStaffReply, error) {
		x, err := s.current(q.RevisionId, q.ExpectedVersion, true)
		if err != nil {
			return nil, err
		}
		if x.form.Offer == 0 || x.doc.Stage != "COMPLETED" && x.doc.Stage != "RETURNED" {
			return nil, ErrOldStaffChanged
		}
		m, err := s.work.pageSession(a.SelfAccess, x.form.Target)
		if err != nil {
			return nil, err
		}
		// 重新载入目标公司门店矩阵，不能靠旧受理读取已收回的工资。
		m.company = x.form.Company
		if err = m.loadMatrix(); err != nil {
			return nil, err
		}
		return x.originalOffer(m)
	})
}

// originalOffer 同时核对受理时的发单摘要及当前全部字段读写权限。
func (x *oldStaffCase) originalOffer(m *pageDraft) (*api.OldStaffReply, error) {
	raw, err := x.Materials.OldStaffOffer(x.ctx, x.tx, x.doc, x.use("old-staff/offer"))
	if err != nil {
		return nil, err
	}
	in := &api.PersonnelIssueRequest{}
	if json.Unmarshal([]byte(raw), in) != nil || !validDirectInput(in) {
		return nil, ErrOldStaffChanged
	}
	intent, err := x.Materials.Keys.EntryIntent(x.doc.TenantID, []byte(issueDigest(in)))
	if err != nil || x.form.Intent != intent {
		return nil, ErrOldStaffChanged
	}
	// 原文必须完整可读，缺少任一授权不返回残缺请求。
	c := &api.EntryPageContent{Name: in.Name, Login: in.Login, Terms: in.Terms, Mode: in.Mode, ProxyKind: in.ProxyKind, ProxyDetail: in.ProxyDetail}
	copy := proto.Clone(c).(*api.EntryPageContent)
	if m.pageFields(c, true) != nil || m.pageFields(copy, false) != nil || !proto.Equal(copy, c) {
		return nil, ErrOldStaffDenied
	}
	return x.originalReply(raw)
}

// originalReply 回传可直接续办的已填字段，缺项不写入默认值。
func (x *oldStaffCase) originalReply(raw string) (*api.OldStaffReply, error) {
	out := x.reply()
	out.Issue = &api.OldStaffOriginal{}
	if json.Unmarshal([]byte(raw), out.Issue) != nil {
		return nil, ErrOldStaffChanged
	}
	return out, nil
}
