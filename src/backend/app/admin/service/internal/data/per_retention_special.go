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
	"fmt"
	"strconv"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	rv "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	up "go-wind-admin/app/admin/service/internal/data/ent/hcmperupload"
	"go-wind-admin/app/admin/service/internal/per"
)

// specialItem 只含当前可由库内引用定位的说明和报告，备注不在此列。
func specialItem(item string) bool { return item == "REASON" || item == "REPORT" }

// classifySpecialScopes 守卫仅核单一原件，多件请求不共用归属证据。
func classifySpecialScopes(ctx context.Context, tx *ent.Tx, out map[SecretLink]per.PurgeScope, uses []*ent.HcmPerRetention) error {
	if len(out) != 1 || len(uses) == 0 {
		return errSecret
	}
	var link SecretLink
	for k := range out {
		link = k
	}
	scope := out[link]
	var err error
	switch link.Item {
	case "REASON":
		scope.Certificate, err = reasonCertificate(ctx, tx, link, uses)
	case "REPORT":
		// 每份用途均须独立匹配对应上传尝试。
		var verified map[int64]bool
		verified, err = verifiedReports(ctx, tx, link.Tenant, uses)
		scope.Certificate = len(verified) == len(uses)
	}
	out[link] = scope
	return err
}

// reasonCertificate 只接受证件更正原因或绑定到证卡照片核验的说明。
func reasonCertificate(ctx context.Context, tx *ent.Tx, link SecretLink, rows []*ent.HcmPerRetention) (bool, error) {
	if len(rows) == 0 {
		return false, nil
	}
	// 一份更正说明只对应一次操作。含档案键的冲突用途不可借照片核验放行。
	for _, v := range rows {
		if strings.HasPrefix(v.ScopeKey, "profile:") || strings.HasPrefix(v.ScopeKey, "profile/") {
			if len(rows) != 1 || !profileIDReason(v.ScopeKey) || v.EmploymentID == nil || v.ScopeKey != fmt.Sprintf("profile:%d:ID/reason", *v.EmploymentID) {
				return false, nil
			}
			return profileReason(ctx, tx, link, v)
		}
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

// recognitionReason 按核验记录引用的完整照片编号和版次批量回查证卡类别。
func recognitionReason(ctx context.Context, tx *ent.Tx, link SecretLink) (bool, error) {
	reviews, err := tx.HcmPerReview.Query().Where(rv.TenantID(link.Tenant), rv.ReasonRef(link.ID)).Select(rv.FieldSourceKey).All(ctx)
	if err != nil || len(reviews) == 0 {
		return false, err
	}
	sources := map[int64]string{}
	for _, r := range reviews {
		if r.SourceKey == nil {
			return false, nil
		}
		parts := strings.Split(*r.SourceKey, "/")
		if len(parts) != 3 || parts[0] != "ASSET" {
			return false, nil
		}
		id, e := strconv.ParseInt(parts[1], 10, 64)
		// 同编号指向不同版次即证据冲突。
		if e != nil || id <= 0 || sources[id] != "" && sources[id] != *r.SourceKey {
			return false, nil
		}
		sources[id] = *r.SourceKey
	}
	return certificateSources(ctx, tx, link.Tenant, sources)
}

// certificateSources 按企业批量取照片归类，不从其他版次借用证据。
func certificateSources(ctx context.Context, tx *ent.Tx, tenant int64, sources map[int64]string) (bool, error) {
	ids := make([]int64, 0, len(sources))
	for id := range sources {
		ids = append(ids, id)
	}
	files, err := tx.HcmPerAsset.Query().Where(a.TenantID(tenant), a.IDIn(ids...)).Select(a.FieldID, a.FieldEdition, a.FieldCategory).All(ctx)
	if err != nil || len(files) != len(ids) {
		return false, err
	}
	for _, file := range files {
		// 登记表和其他材料原件可能夹带证卡，其说明仍须有直接的证卡照片依据。
		if !certificatePhoto(file) || file.Edition <= 0 || sources[file.ID] != fmt.Sprintf("ASSET/%d/%d", file.ID, file.Edition) {
			return false, nil
		}
	}
	return true, nil
}

// verifiedReports 批量查验受控问题报告，计期与最终清除守卫使用相同依据。
func verifiedReports(ctx context.Context, tx *ent.Tx, tenant int64, rows []*ent.HcmPerRetention) (map[int64]bool, error) {
	var ids, uploads []int64
	for _, row := range rows {
		if id, ok := importReportScope(row.ScopeKey); ok {
			ids = append(ids, row.SecretID)
			uploads = append(uploads, id)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	// 只核对标识，不读取原密文。
	secrets, err := tx.HcmPerSecret.Query().Where(s.TenantID(tenant), s.IDIn(ids...), s.Item("REPORT"), s.CaseIDIsNil(), s.CommandIDNotNil()).Select(s.FieldID, s.FieldCommandID).All(ctx)
	if err != nil {
		return nil, err
	}
	attempts, err := tx.HcmPerUpload.Query().Where(up.TenantID(tenant), up.IDIn(uploads...)).Select(up.FieldID, up.FieldBookID, up.FieldCommandID, up.FieldActorKey, up.FieldDeadline, up.FieldFirstAt).All(ctx)
	if err != nil {
		return nil, err
	}
	return matchReports(rows, retentionIndex(secrets, func(v *ent.HcmPerSecret) int64 { return v.ID }), retentionIndex(attempts, func(v *ent.HcmPerUpload) int64 { return v.ID })), nil
}

// matchReports 受控报告继承原上传者与截止，不能借用其他命令、主体或随意填入的期限。
func matchReports(rows []*ent.HcmPerRetention, secrets map[int64]*ent.HcmPerSecret, attempts map[int64]*ent.HcmPerUpload) map[int64]bool {
	out := map[int64]bool{}
	for _, v := range rows {
		id, ok := importReportScope(v.ScopeKey)
		a, secret := attempts[id], secrets[v.SecretID]
		if !ok || secret == nil || a == nil || secret.CommandID == nil || a.CommandID != *secret.CommandID || a.BookID != v.BookID {
			continue
		}
		// 问题清单不挂人员单，归单副本有自己的保留时钟。
		if v.CaseID != nil || v.EmploymentID != nil || v.ProfileID != nil || v.SubjectKey == nil || *v.SubjectKey != a.ActorKey {
			continue
		}
		if originalReportDeadline(v, a) {
			out[v.ID] = true
		}
	}
	return out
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

// originalReportDeadline 截止必须与上传记录相同且不超过首次上传后一天。
func originalReportDeadline(v *ent.HcmPerRetention, a *ent.HcmPerUpload) bool {
	return v.DueAt != nil && v.DueAt.Equal(a.Deadline) && a.FirstAt.Before(a.Deadline) && !a.Deadline.After(a.FirstAt.Add(24*time.Hour))
}
