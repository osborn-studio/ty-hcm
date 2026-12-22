// grantdiff 比较切换前后的实际有效权限明细。
package grantdiff

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/scopeproof"
)

var (
	errInvalidEntry   = errors.New("权限明细主键或授权来源无效")
	errDuplicateEntry = errors.New("权限明细语义键重复")
)

// Entry 是一条带租户、成员及绑定身份的权限明细。
type Entry struct {
	TenantID  uint32         // 租户主键
	MemberID  uint32         // 成员主键
	BindingID int64          // 成员绑定主键
	Row       scopeproof.Row // 完整权限范围及授权来源
}

// Report 是切换后新增及撤销的权限明细。
type Report struct {
	Added   []Entry // 切换后新增的权限
	Removed []Entry // 切换后撤销的权限
}

// semanticKey 排除显示名称，并将截止时刻归一为同一瞬时。
type semanticKey struct {
	tenantID  uint32    // 租户主键
	memberID  uint32    // 成员主键
	bindingID int64     // 成员绑定主键
	bookID    int64     // 账套主键
	directID  int64     // 直授原件标识
	grantID   int64     // 角色授权修订标识
	roleID    int64     // 平台角色
	itemID    string    // 核准事项标识
	objectID  string    // 目录叶级对象标识
	kind      string    // 稳定对象类型
	key       string    // 业务对象键
	group     string    // 工资组限制
	first     string    // 首个业务日
	last      string    // 末个业务日
	until     time.Time // 统一时区后的截止时刻
}

// Compare 计算切换前后的实际有效权限差额，不修改输入。
func Compare(before, after []Entry) (Report, error) {
	beforeSet, err := indexEntries(before)
	if err != nil {
		return Report{}, err
	}
	afterSet, err := indexEntries(after)
	if err != nil {
		return Report{}, err
	}
	// 两侧各自排除已有语义键，再对独立结果切片排序。
	added := missingEntries(afterSet, beforeSet)
	removed := missingEntries(beforeSet, afterSet)
	sortEntries(added)
	sortEntries(removed)
	return Report{Added: added, Removed: removed}, nil
}

// indexEntries 校验单侧输入并拒绝重复语义键。
func indexEntries(entries []Entry) (map[semanticKey]Entry, error) {
	indexed := make(map[semanticKey]Entry, len(entries))
	// 每条权限必须先通过完整性和来源互斥校验。
	for _, entry := range entries {
		if err := validateEntry(entry); err != nil {
			return nil, err
		}
		key := keyOf(entry)
		if _, exists := indexed[key]; exists {
			return nil, errDuplicateEntry
		}
		indexed[key] = entry
	}
	return indexed, nil
}

// validateEntry 校验正数主键及直授、角色来源的互斥关系。
func validateEntry(entry Entry) error {
	if entry.TenantID == 0 || entry.MemberID == 0 || entry.BindingID <= 0 || entry.Row.BookID <= 0 {
		return errInvalidEntry
	}
	if !validSource(entry.Row) {
		return errInvalidEntry
	}
	return nil
}

// validSource 仅接受纯直授或完整角色授权两种来源。
func validSource(row scopeproof.Row) bool {
	direct := row.DirectID > 0 && row.RoleID == 0 && row.GrantID == 0
	role := row.DirectID == 0 && row.RoleID > 0 && row.GrantID > 0
	return direct || role
}

// keyOf 复制全部权限语义，并排除三个显示名称。
func keyOf(entry Entry) semanticKey {
	row := entry.Row
	return semanticKey{
		tenantID: entry.TenantID, memberID: entry.MemberID, bindingID: entry.BindingID,
		bookID: row.BookID, directID: row.DirectID, grantID: row.GrantID, roleID: row.RoleID,
		itemID: row.ItemID, objectID: row.ObjectID, kind: row.Kind, key: row.Key, group: row.Group,
		first: row.First, last: row.Last, until: row.Until.UTC(),
	}
}

// missingEntries 返回来源集合中不存在于另一集合的权限。
func missingEntries(source, other map[semanticKey]Entry) []Entry {
	var result []Entry
	// 仅按语义键判断归属，显示名称不影响差额。
	for key, entry := range source {
		if _, exists := other[key]; !exists {
			result = append(result, entry)
		}
	}
	return result
}

// sortEntries 按完整语义键稳定排序，不依赖输入或映射遍历顺序。
func sortEntries(entries []Entry) {
	slices.SortStableFunc(entries, func(left, right Entry) int {
		return compareKeys(keyOf(left), keyOf(right))
	})
}

// compareKeys 为所有参与比较的字段提供确定的字典序。
func compareKeys(left, right semanticKey) int {
	return cmp.Or(
		cmp.Compare(left.tenantID, right.tenantID), cmp.Compare(left.memberID, right.memberID),
		cmp.Compare(left.bindingID, right.bindingID), cmp.Compare(left.bookID, right.bookID),
		cmp.Compare(left.directID, right.directID), cmp.Compare(left.grantID, right.grantID),
		cmp.Compare(left.roleID, right.roleID), cmp.Compare(left.itemID, right.itemID),
		cmp.Compare(left.objectID, right.objectID), cmp.Compare(left.kind, right.kind),
		cmp.Compare(left.key, right.key), cmp.Compare(left.group, right.group),
		cmp.Compare(left.first, right.first), cmp.Compare(left.last, right.last),
		left.until.Compare(right.until),
	)
}
