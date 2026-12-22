// 无人员档案首管的独立批准仅供本机恢复命令使用；批准资料不写回人员目录。
package adminrecovery

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmprovision"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// registration 是独立审批渠道交付的单份核准件。只接收稳定编号、版本、批准引用和摘要。
type registration struct {
	TenantID  uint32    `json:"tenantId"`        // 核准企业
	BookID    int64     `json:"bookId"`          // 原始管理账套
	UserID    uint32    `json:"userId"`          // 原首管账号
	MemberID  uint32    `json:"memberId"`        // 原始成员
	Epoch     int64     `json:"epoch"`           // 批准时账号代次
	Catalog   string    `json:"catalogVersion"`  // 管理人登记版本
	Provision string    `json:"provisionDigest"` // 原开通申请摘要
	Person    string    `json:"personDigest"`    // 本次核准身份摘要
	Approval  string    `json:"approval"`        // 本次批准号
	Request   string    `json:"requestId"`       // 仅本次受理使用
	From      time.Time `json:"from"`            // 最早允许办理时刻
	Until     time.Time `json:"until"`           // 本次授权截止，不含
}

// approvalFile 严格读取一份受控核准资料，拒绝过大、重复字段、额外内容和未知格式。
func approvalFile() (registration, error) {
	var result registration
	file, err := os.Open(os.Getenv("PLAT_RECOVERY_APPROVAL_FILE"))
	if err != nil {
		return result, ErrForbidden
	}
	defer cleanup.Finish(file.Close)
	// 限制为普通小文件，无效输入不随错误信息回传。
	const limit = 8192
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return result, ErrForbidden
	}
	raw, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || len(raw) > limit || !approvedFields(raw) || json.Unmarshal(raw, &result) != nil {
		return registration{}, ErrForbidden
	}
	return result, nil
}

// approvedFields 复用核准目录的严格 JSON 校验，字段名逐字匹配，禁止大小写变体覆盖原值。
func approvedFields(raw []byte) bool {
	var fields map[string]json.RawMessage
	if !scopecatalog.ValidDocument(raw) || json.Unmarshal(raw, &fields) != nil {
		return false
	}
	// 只接受完整的单份核准件，不接受多个候选供运维自行挑选。
	required := []string{"tenantId", "bookId", "userId", "memberId", "epoch", "catalogVersion",
		"provisionDigest", "personDigest", "approval", "requestId", "from", "until"}
	for _, key := range required {
		if fields[key] == nil {
			return false
		}
	}
	return len(fields) == len(required)
}

// matches 仅接受登记范围和独立批准同时匹配当前请求，禁止原批准号兼作身份标识。
func (r registration) matches(op *operation) bool {
	digest, err := hex.DecodeString(r.Provision)
	if err != nil || len(digest) != sha256.Size || r.From.IsZero() || r.From.After(op.at) || !r.Until.Equal(op.Until) {
		return false
	}
	// 核准件不含人员键，重算时使用本企业原开通摘要区分同名登记。
	person := sha256.Sum256([]byte(r.Provision + "\n" + op.PersonKey))
	return r.Person == fmt.Sprintf("%x", person) && r.Catalog == op.catalog && r.Epoch > 0 &&
		r.TenantID == op.TenantID && r.BookID == op.BookID && r.UserID == op.UserID && r.MemberID == op.member &&
		r.Approval == op.Approval && r.Request == op.RequestID && r.Approval != op.PersonKey && r.Request != op.PersonKey
}

// verifyRegistration 核准件必须命中平台的原始开通结果、未绑定身份和自然到期分配。
func (op *operation) verifyRegistration(ctx context.Context) error {
	r, err := approvalFile()
	if err != nil || !r.matches(op) {
		return ErrForbidden
	}
	if err = roles.VerifyPresets(ctx, op.tx, op.TenantID); err != nil {
		return err
	}
	if err = op.originalAdmin(ctx, r.Provision); err != nil {
		return err
	}
	// 重放时仍需匹配原独立批准全文，不能替换版本、时刻或身份。
	raw, err := json.Marshal(r)
	if err != nil {
		return ErrForbidden
	}
	op.approvalDigest, op.approvalEpoch = fmt.Sprintf("%x", sha256.Sum256(raw)), r.Epoch
	return nil
}

// originalAdmin 只受理企业开通的首名管理员及原账套，不以用户名、租户管理员字段或角色名称推断。
func (op *operation) originalAdmin(ctx context.Context, digest string) error {
	record, err := op.tx.HcmProvision.Query().Where(hcmprovision.TenantID(int64(op.TenantID)),
		hcmprovision.InitialBookID(op.BookID), hcmprovision.AdminUserID(int64(op.UserID)), hcmprovision.State("ACTIVE"),
		hcmprovision.Digest(digest)).Only(ctx)
	if err != nil || record.Evidence == op.Approval || record.RequestKey == op.RequestID {
		return ErrForbidden
	}
	return op.initialEvidence(ctx, record.Evidence)
}
