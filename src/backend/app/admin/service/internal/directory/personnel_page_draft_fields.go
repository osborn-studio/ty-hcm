// 暂存允许缺项，已提供的内容仍受格式和当前公司门店资料权限约束。
package directory

import (
	"slices"
	"strings"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// pageLeaves 将页面字段映射到既有资料矩阵的最小叶子。
var pageLeaves = map[string]string{
	"name": "name", "login": "registration", "mode": "proxyReason", "proxyKind": "proxyReason", "proxyDetail": "proxyReason",
	"company": "company", "store": "store", "position": "position", "start": "date", "employment": "relation",
	"probationEnd": "date", "noProbation": "date", "supervisor": "supervisor", "seat": "exemptReason", "exemptReason": "exemptReason",
	"payGroup": "payGroup", "amount": "salary",
}

// pageFields 权限撤回后读时裁剪，写时不能覆盖被隐藏的内容。
func (m *pageDraft) pageFields(content *api.EntryPageContent, write bool) error {
	if content.RehireEmploymentNo != "" && m.entrySession != nil {
		if _, err := m.exitedJob(content.RehireEmploymentNo); err != nil {
			return roles.ErrForbidden
		}
	}
	// 返聘必须先核原工作，再按目标公司矩阵逐字段裁剪。
	return m.projectContent(content, write)
}

// projectContent 只检查实际提交的字段和安排，不能整组代替叶子权限。
func (m *pageDraft) projectContent(content *api.EntryPageContent, write bool) error {
	for _, msg := range []protoreflect.Message{content.ProtoReflect(), content.GetTerms().ProtoReflect()} {
		var denied bool
		// 仅遍历实际传入的值，嵌套安排单独逐字段处理。
		msg.Range(func(field protoreflect.FieldDescriptor, _ protoreflect.Value) bool {
			if field.Message() != nil || pageFieldAllowed(m.matrix, field.JSONName(), write) {
				return true
			}
			if write {
				denied = true
				return false
			}
			msg.Clear(field)
			return true
		})
		// 已填项任一不可写则整稿拒绝。
		if denied {
			return roles.ErrForbidden
		}
	}
	return nil
}

// loadMatrix 不用默认值替代缺失的已发布矩阵。
func (m *pageDraft) loadMatrix() error {
	versions, err := perstore.LoadFieldVersions(m.ctx, m.Tx.Client(), int64(m.Actor.TenantID), []string{m.company})
	if err != nil {
		return err
	}
	fields, ok := versions.Resolve(m.company, int64(m.org))
	if !ok {
		return roles.ErrForbidden
	}
	m.matrix = fields.Matrix
	return nil
}

// validPageContent 草稿只检查已填内容，联动规则由发单再次完整检查。
func validPageContent(v *api.EntryPageContent) bool {
	t := v.GetTerms()
	if t == nil || !matchKey(t.Company) || t.Store == "" || v.Login != "" && !validKey(v.Login) {
		return false
	}
	if v.Mode != "" && v.Mode != "SELF" && v.Mode != "PROXY" || t.Seat != "" && t.Seat != "COUNT" && t.Seat != "EXEMPT" {
		return false
	}
	// 工资和日历按正式输入格式检查。
	if t.Amount != "" && !per.ValidSalaryAmount(t.Amount) || !pageDates(t) {
		return false
	}
	return validPageTexts(v)
}

// validPageTexts 各项说明、名称和选择键保持正式输入的长度及格式上限。
func validPageTexts(v *api.EntryPageContent) bool {
	t := v.Terms
	for _, text := range []string{v.Name, v.ProxyDetail, t.ExemptReason} {
		if text != "" && !orgText(text) {
			return false
		}
	}
	for _, key := range []string{t.Position, t.PayGroup, t.Supervisor, v.ProxyKind, t.Employment} {
		if key != "" && (!validKey(key) || strings.TrimSpace(key) != key) {
			return false
		}
	}
	return true
}

// pageDates 不用本地时区猜测日期。
func pageDates(t *api.PersonnelIssueTerms) bool {
	for _, value := range []string{t.Start, t.ProbationEnd} {
		if value != "" {
			if _, err := time.Parse(time.DateOnly, value); err != nil {
				return false
			}
		}
	}
	return true
}

// pageFieldAllowed 发单、草稿读写和输入控件使用同一个字段映射。
func pageFieldAllowed(m per.FieldMatrix, key string, write bool) bool {
	if key == "rehireEmploymentNo" {
		key = "login"
	}
	leaf, ok := pageLeaves[key]
	return ok && m.Allows("handle", leaf, write)
}

// pageEditable 顺序固定，不把只读项或不可见项交给填写控件。
func pageEditable(m per.FieldMatrix) []string {
	var keys []string
	for key := range pageLeaves {
		if pageFieldAllowed(m, key, true) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}

// issuePageFields 按当前门店矩阵复验发起内容，不接受绕过暂存的越权值。
func (e *entrySession) issuePageFields(in *api.PersonnelIssueRequest) error {
	matrix, err := e.arrangementMatrix()
	if err != nil {
		return err
	}
	draft := pageDraft{matrix: matrix}
	c := &api.EntryPageContent{RehireEmploymentNo: in.RehireEmploymentNo, Terms: in.Terms, Name: in.Name, Login: in.Login, Mode: in.Mode, ProxyKind: in.ProxyKind, ProxyDetail: in.ProxyDetail}
	return draft.pageFields(c, true)
}
