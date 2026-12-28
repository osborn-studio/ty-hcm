// 说明和报告只在既有库内引用能证明其证卡归属时取得清除资格，不能按类别猜测内容。
//
// 当前无法定位、仍由 PurgeGuard 拒绝并告警的类别（不自行推断或放宽）：
//   - NOTE：仅存工作版本与密文，库内无敏感内容分类标志，无法证明是否夹带证卡；
//   - REASON：profile 的 NAME/PHONE 原因、entry/proxy 代录原因及其他非 profile:<工作>:ID/reason、
//     非证卡照片核验引用的说明；
//   - REPORT：非 import/<上传>/report 且命令不能与 hcm_per_upload 对应的报告；平台
//     hcm_per_artifact 的 REPORT/SOURCE 文件不属于本表密文清理范围，另行交接；
//   - ASSET：既有证卡类别以外的普通附件与无归档类别证明的附件。
package data

import (
	"context"
	"strconv"
	"strings"

	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	rv "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	up "go-wind-admin/app/admin/service/internal/data/ent/hcmperupload"
	"go-wind-admin/app/admin/service/internal/per"
)

// specialItem 只含当前可由库内引用定位的说明和报告，备注不在此列。
func specialItem(item string) bool { return item == "REASON" || item == "REPORT" }

// specialScope 先核主体归属和跨人标记，内容证卡资格必须另从库内引用取得。
func specialScope(_ SecretLink, uses []*ent.HcmPerRetention) (per.PurgeScope, bool) {
	scope := per.PurgeScope{}
	for _, v := range uses {
		if v.SubjectKey == nil || *v.SubjectKey == "" {
			return scope, false
		}
		if *v.SubjectKey != *uses[0].SubjectKey {
			scope.Mixed = true
		}
	}
	return scope, len(uses) > 0
}

// classifySpecialScopes 只给能定位到证卡资料或受控上传报告的说明、报告置证卡标记。
func classifySpecialScopes(ctx context.Context, tx *ent.Tx, out map[SecretLink]per.PurgeScope, uses []*ent.HcmPerRetention) error {
	group := map[int64][]*ent.HcmPerRetention{}
	for _, v := range uses {
		group[v.SecretID] = append(group[v.SecretID], v)
	}
	for link := range out {
		// 非特殊类别保留既有证卡分类，不能被本步骤覆盖。
		if !specialItem(link.Item) {
			continue
		}
		ok, err := specialCertificate(ctx, tx, link, group[link.ID])
		if err != nil {
			return err
		}
		scope := out[link]
		scope.Certificate = ok
		out[link] = scope
	}
	return nil
}

// specialCertificate 按固定库内定位取得资格，没有证据返回 false。
func specialCertificate(ctx context.Context, tx *ent.Tx, link SecretLink, rows []*ent.HcmPerRetention) (bool, error) {
	switch link.Item {
	case "REASON":
		return reasonCertificate(ctx, tx, link, rows)
	case "REPORT":
		return reportCertificate(ctx, tx, link, rows)
	default:
		return false, nil
	}
}

// reasonCertificate 只接受证件更正原因或绑定到证卡照片核验的说明。
func reasonCertificate(ctx context.Context, tx *ent.Tx, link SecretLink, rows []*ent.HcmPerRetention) (bool, error) {
	if len(rows) == 0 {
		return false, nil
	}
	allProfile := true
	for _, row := range rows {
		if !profileIDReason(row.ScopeKey) {
			allProfile = false
			break
		}
	}
	if allProfile {
		return true, nil
	}
	return recognitionReason(ctx, tx, link)
}

// profileIDReason 仅认 profile:<工作>:ID/reason，姓名或手机说明不套证件期限。
func profileIDReason(scope string) bool {
	if !strings.HasPrefix(scope, "profile:") || !strings.HasSuffix(scope, ":ID/reason") {
		return false
	}
	id := strings.TrimSuffix(strings.TrimPrefix(scope, "profile:"), ":ID/reason")
	value, err := strconv.ParseInt(id, 10, 64)
	return err == nil && value > 0 && strconv.FormatInt(value, 10) == id
}

// recognitionReason 沿照片核验说明引用回查原照片类别，类别不是证卡即拒绝。
func recognitionReason(ctx context.Context, tx *ent.Tx, link SecretLink) (bool, error) {
	reviews, err := tx.HcmPerReview.Query().Where(rv.TenantID(link.Tenant), rv.ReasonRef(link.ID)).Select(rv.FieldSourceKey).All(ctx)
	if err != nil || len(reviews) == 0 {
		return false, err
	}
	for _, row := range reviews {
		if row.SourceKey == nil {
			return false, nil
		}
		ok, err := certificateAssetSource(ctx, tx, link.Tenant, *row.SourceKey)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// certificateAssetSource 解析 ASSET/<编号>/<版次>，按既有证卡照片类别判断。
func certificateAssetSource(ctx context.Context, tx *ent.Tx, tenant int64, source string) (bool, error) {
	parts := strings.Split(source, "/")
	if len(parts) != 3 || parts[0] != "ASSET" {
		return false, nil
	}
	id, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != parts[1] {
		return false, nil
	}
	file, err := tx.HcmPerAsset.Query().Where(a.TenantID(tenant), a.ID(id)).Select(a.FieldCategory).Only(ctx)
	if ent.IsNotFound(err) {
		return false, nil
	}
	return err == nil && certificateAsset(file), err
}

// reportCertificate 只接受 source=import/<上传>/report 且与上传命令一致的受控报告。
func reportCertificate(ctx context.Context, tx *ent.Tx, link SecretLink, rows []*ent.HcmPerRetention) (bool, error) {
	if len(rows) == 0 {
		return false, nil
	}
	command, ok, err := reportCommand(ctx, tx, link)
	if err != nil || !ok {
		return false, err
	}
	check := reportCheck{ctx: ctx, tx: tx, tenant: link.Tenant, command: command}
	// 每份用途都必须对应同命令的真实上传记录。
	for _, row := range rows {
		ok, err = check.row(row)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// reportCheck 复用同一企业和原命令核对受控上传报告。
type reportCheck struct {
	ctx     context.Context
	tx      *ent.Tx
	tenant  int64
	command int64
}

// reportCommand 读取报告原密文的命令和单据归属，人员单据报告不走此路。
func reportCommand(ctx context.Context, tx *ent.Tx, link SecretLink) (int64, bool, error) {
	secret, err := tx.HcmPerSecret.Query().Where(s.TenantID(link.Tenant), s.ID(link.ID)).Select(s.FieldCommandID, s.FieldCaseID).Only(ctx)
	if err != nil || secret.CommandID == nil || secret.CaseID != nil {
		return 0, false, err
	}
	return *secret.CommandID, true, nil
}

// row 核对一条用途的上传编号与真实上传命令。
func (c reportCheck) row(row *ent.HcmPerRetention) (bool, error) {
	uploadID, ok := importReportScope(row.ScopeKey)
	if !ok {
		return false, nil
	}
	found, err := c.tx.HcmPerUpload.Query().Where(up.TenantID(c.tenant), up.ID(uploadID), up.BookID(row.BookID),
		up.CommandID(c.command)).Select(up.FieldID).Only(c.ctx)
	if ent.IsNotFound(err) {
		return false, nil
	}
	return err == nil && found.ID == uploadID, err
}

// importReportScope 只定位预检问题报告的标准用途键。
func importReportScope(scope string) (int64, bool) {
	if !strings.HasPrefix(scope, "import/") || !strings.HasSuffix(scope, "/report") {
		return 0, false
	}
	id := strings.TrimSuffix(strings.TrimPrefix(scope, "import/"), "/report")
	value, err := strconv.ParseInt(id, 10, 64)
	return value, err == nil && value > 0 && strconv.FormatInt(value, 10) == id
}
