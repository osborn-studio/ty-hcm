// Package bookopening 以独立开账核准项作为创建账套的唯一入口。
package bookopening

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/identity"
)

var (
	ErrInvalid   = errors.New("账套申请无效")  // 输入不合法
	ErrConflict  = errors.New("账套申请冲突")  // 申请冲突
	ErrForbidden = errors.New("账套申请未核准") // 当前账号未获权
)

// Store 只读核准配置由服务部署侧提供，前端不能编辑。
type Store struct{ db *ent.Client } // 共用业务连接池

// New 由企业整合目录装配。
func New(db *ent.Client) *Store { return &Store{db: db} }

// approval 绑定一个企业、一次账号身份和精确的可选组合。
type approval struct {
	TenantID      uint32    `json:"tenantId"`        // 企业稳定编号
	OperatorID    uint32    `json:"operatorId"`      // 开账人
	MemberID      uint32    `json:"memberId"`        // 开账成员
	Epoch         int64     `json:"epoch"`           // 开账资格绑定身份代次
	ID            string    `json:"approvalId"`      // 唯一批准编号
	OrgID         uint32    `json:"orgId"`           // 已有组织
	AdminEpoch    int64     `json:"adminEpoch"`      // 首管身份代次
	AdminMemberID uint32    `json:"adminMemberId"`   // 已核准的企业成员
	AdminID       uint32    `json:"adminId"`         // 核准首管
	From          time.Time `json:"from"`            // 首管起点
	Until         time.Time `json:"until"`           // 首管截止
	Purpose       string    `json:"purpose"`         // 主核算或汇总
	Business      string    `json:"business"`        // 核算业务
	Children      bool      `json:"includeChildren"` // 范围是否包含下级
	Evidence      string    `json:"evidence"`        // 独立审批凭据
}

// catalog 每次从受控文件重读，无法确认版本时不接受提交。
func catalog() ([]approval, error) {
	path := os.Getenv("PLAT_BOOK_APPROVAL_FILE")
	if path == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) > 1<<20 {
		return nil, ErrForbidden
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	var entries []approval
	if d.Decode(&entries) != nil || d.Decode(new(any)) != io.EOF {
		return nil, ErrForbidden
	}
	return entries, nil
}

// available 按稳定身份和当前时间过滤，拒绝歧义的批准编号。
func available(a identity.Actor) ([]approval, error) {
	all, err := catalog()
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []approval
	for _, r := range all {
		if r.TenantID != a.TenantID {
			continue
		}
		if seen[r.ID] {
			return nil, ErrForbidden
		}
		seen[r.ID] = true
		if r.approved(a, time.Now()) {
			out = append(out, r)
		}
	}
	return out, nil
}

// approved 开账人及首管的批准窗口必须已生效。
func (r approval) approved(a identity.Actor, now time.Time) bool {
	return a.ContextCurrent() && a.SelectionEnabled && r.OperatorID == a.UserID && r.MemberID == a.MembershipID && r.Epoch == a.Epoch &&
		r.AdminEpoch > 0 && r.AdminMemberID > 0 && r.AdminID > 0 && r.OrgID > 0 && r.ID != "" && len(r.ID) <= 128 && a.MembershipID > 0 && r.Business == "HR" &&
		(r.Purpose == "PRIMARY" || r.Purpose == "SUMMARY") && !now.Before(r.From) && now.Before(r.Until) && strings.TrimSpace(r.Evidence) != ""
}

// option 向用户展示同一份已批准的组合，隐藏批准依据和操作者身份代次。
func (r approval) option(org, name string) *api.BookApproval {
	return &api.BookApproval{ApprovalId: r.ID, OrgId: r.OrgID, OrgName: org, AdminId: r.AdminID, AdminName: name,
		From: r.From.Format(time.RFC3339Nano), Until: r.Until.Format(time.RFC3339Nano), Purpose: r.Purpose,
		IncludeChildren: r.Children, Business: r.Business}
}
