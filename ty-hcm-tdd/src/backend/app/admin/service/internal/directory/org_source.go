// 仅接收受控文件中的组织审批材料，客户端没有覆盖字段的入口。
package directory

import (
	"bytes"
	"context"
	"encoding/json"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/orgcompare"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"google.golang.org/protobuf/encoding/protojson"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

// orgSeed 根据明确编号和原编码核对既有组织。
type orgSeed struct {
	ID    uint32 `json:"id"`    // Holo 原编号
	Code  string `json:"code"`  // 原编码
	Kind  string `json:"kind"`  // 业务分类
	Brand string `json:"brand"` // 品牌键
}

// orgPermit 独立复核人与申请人不得为同一自然人。
type orgPermit struct {
	Applicant string          `json:"applicant"` // 原申请人
	Approver  string          `json:"approver"`  // 批准人
	Evidence  string          `json:"evidence"`  // 核准依据
	Until     *time.Time      `json:"until"`     // 最晚受理时刻
	Change    json.RawMessage `json:"change"`    // 核准原文
}

// orgSource 按企业唯一归档，历史版本不随文件替换发生变更。
type orgSource struct {
	TenantID    uint32                 `json:"tenantId"`           // 来源企业
	BookID      int64                  `json:"bookId,string"`      // 初始账套
	RootID      uint32                 `json:"rootId"`             // 稳定根
	Baseline    []orgSeed              `json:"baseline"`           // 初次接入清册
	BaselineOn  string                 `json:"baselineOn"`         // 起始日
	Evidence    string                 `json:"evidence"`           // 依据
	Reviewer    string                 `json:"reviewer"`           // 复核人员
	Policies    orgPolicies            `json:"policies,omitempty"` // 独立核准的低风险变更政策
	Approvals   []orgPermit            `json:"approvals"`          // 核准事项
	Previous    []orgcompare.Candidate `json:"previous"`           // 原只读门店目录
	Facts       orgfacts.Bundle        `json:"facts"`              // 核算责任依据
	FactReaders []string               `json:"factReaders"`        // 允许查看本账整份汇总的人员
}

// readOrgSource 限制文件规模且拒绝尾随数据和未知字段。
func readOrgSource(tenant uint32) (*orgSource, error) {
	path := os.Getenv("PLAT_ORG_APPROVAL_FILE")
	if path == "" {
		return nil, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, ErrConflict
	}
	defer cleanup.Finish(f.Close)
	// 超出上限直接拒绝，防止把截断的数组当成通过复核。
	r := &io.LimitedReader{R: f, N: 8 << 20}
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	var rows []*orgSource
	if d.Decode(&rows) != nil || rows == nil || d.Decode(new(any)) != io.EOF || r.N <= 0 {
		return nil, ErrConflict
	}
	return orgSourceFor(rows, tenant)
}

// orgSourceFor 未配置的其他企业仍沿用通用目录。
func orgSourceFor(rows []*orgSource, tenant uint32) (*orgSource, error) {
	var source *orgSource
	for _, s := range rows {
		if s == nil || s.TenantID == 0 {
			return nil, ErrConflict
		}
		if s.TenantID != tenant {
			continue
		}
		if source != nil || s.BookID <= 0 || s.RootID == 0 || !orgText(s.Reviewer) || !orgText(s.Evidence) {
			return nil, ErrConflict
		}
		source = s
	}
	return source, nil
}

// orgText 拒绝空白或超长核准依据。
func orgText(v string) bool {
	return v != "" && strings.TrimSpace(v) == v && utf8.RuneCountInString(v) <= 500 && !strings.ContainsRune(v, 0)
}

// parse 只接受协议中定义的字段名和枚举动作。
func (s orgPermit) parse() (*api.OrgApproval, error) {
	a := &api.OrgApproval{}
	if protojson.Unmarshal(s.Change, a) != nil || !validKey(a.ApprovalId) || strings.HasPrefix(a.ApprovalId, "baseline-") {
		return nil, ErrConflict
	}
	if !orgText(s.Evidence) || !orgText(s.Applicant) || !orgText(s.Approver) || s.Applicant == s.Approver || !orgText(a.Reason) {
		return nil, ErrConflict
	}
	// 核对稳定编号约束，合并以外的动作不能带承接方。
	switch a.Action {
	case "CREATE", "UPDATE", "MOVE", "MERGE", "DISABLE":
		if (a.Action == "CREATE") != (a.OrgId == 0) || (a.Action == "MERGE") != (a.MergeId != 0) {
			return nil, ErrConflict
		}
	default:
		return nil, ErrConflict
	}
	if !orgText(a.Name) || !orgText(a.Code) || a.Brand != strings.TrimSpace(a.Brand) {
		return nil, ErrConflict
	}
	return a, nil
}

// protectHistory 原目录不能绕过已经接入的组织审批，撤下材料也不回退。
func (c *command) protectHistory(ctx context.Context, db *ent.Client) error {
	if c.kind != "org" {
		return nil
	}
	source, err := readOrgSource(c.op.TenantID)
	if err != nil || source != nil {
		return ErrConflict
	}
	// 独立目录和整合入口都必须识别已发布历史。
	used, err := db.HcmOrgVersion.Query().Where(hcmorgversion.TenantID(int64(c.op.TenantID))).Exist(ctx)
	if err != nil {
		return err
	}
	if used {
		return ErrConflict
	}
	return nil
}

// orgPolicies 受控资料中的可选政策，解析失败只关闭直存，不能中断现有合法审批。
type orgPolicies []orgPolicy

// UnmarshalJSON 独立校验整个政策集，格式损坏或缺证不能只拿其余行放行。
func (ps *orgPolicies) UnmarshalJSON(raw []byte) error {
	*ps = nil
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	var rows []orgPolicy
	if d.Decode(&rows) != nil {
		return nil
	}
	for _, p := range rows {
		if !allowedPolicyUse(p.Action, p.Fields) || !orgText(p.Evidence) || !orgText(p.Approver) || !orgText(p.Version) {
			return nil
		}
		if p.RootID == 0 || p.TenantID == 0 || p.BookID <= 0 || p.From.IsZero() || !p.From.Before(p.Until) {
			return nil
		}
	}
	*ps = rows
	return nil
}
