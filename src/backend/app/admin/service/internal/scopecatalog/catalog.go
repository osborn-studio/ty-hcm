// Package scopecatalog 从受控本地文件解析企业账套独立的 B0 可转授权目录。
package scopecatalog

import (
	"errors"
	"strconv"
)

// ErrInvalid 表示目录参数、文件或内容不合法。
var ErrInvalid = errors.New("授权目录输入不合法")

// Object 是一个已核准的叶级业务对象。
type Object struct {
	ID    string `json:"id"`    // 对象稳定标识
	Name  string `json:"name"`  // 对象展示名称
	Kind  string `json:"kind"`  // 受控对象类型
	Key   string `json:"key"`   // 对象稳定键
	Group string `json:"group"` // 可选工资组约束
}

// Item 是一个可转授权业务事项及其对象集合。
type Item struct {
	ID       string   `json:"id"`                // 事项稳定标识
	Name     string   `json:"name"`              // 事项展示名称
	Resource string   `json:"resource"`          // 业务资源
	Action   string   `json:"action"`            // 原子动作
	Profile  *Profile `json:"profile,omitempty"` // 受控字段、状态和流程，缺省沿用无状态事项
	Objects  []Object `json:"objects"`           // 已核准对象
}

// Manager 是一个可转授管理账号及其可信人员键。
type Manager struct {
	UserID    uint32 `json:"userId"`    // 平台账号标识
	PersonKey string `json:"personKey"` // 可信自然人键
}

// Label 只提供显示名，不赋予任何对象权限。
type Label struct {
	ID   string `json:"id"`   // 业务编号
	Name string `json:"name"` // 中文名称
}

// Catalog 是一个企业账套的独立受控目录版本。
type Catalog struct {
	PayGroups []Label   `json:"payGroups,omitempty"` // 工资组名称
	Worksites []Label   `json:"worksites,omitempty"` // 工作地点名称
	TenantID  uint32    `json:"tenantId"`            // 企业标识
	BookID    string    `json:"bookId"`              // 账套十进制标识
	Version   string    `json:"version"`             // 核准版本
	Managers  []Manager `json:"managers"`            // 可转授管理人
	Items     []Item    `json:"items"`               // 可转授权事项
}

// Load 读取受控 JSON 数组，只返回完全匹配的企业账套目录。
func Load(tenantID uint32, bookID int64) (Catalog, error) {
	// 非法调用参数不触发文件读取。
	if tenantID == 0 || bookID <= 0 {
		return Catalog{}, ErrInvalid
	}
	catalogs, err := checkedCatalogs()
	if err != nil {
		return Catalog{}, ErrInvalid
	}
	return selectCatalog(catalogs, tenantID, strconv.FormatInt(bookID, 10)), nil
}

// selectCatalog 只选择完全匹配的企业和账套。
func selectCatalog(catalogs []Catalog, tenantID uint32, bookID string) Catalog {
	// 全程不将其他企业或账套内容复制到结果。
	for _, catalog := range catalogs {
		if catalog.TenantID == tenantID && catalog.BookID == bookID {
			return catalog
		}
	}
	return Catalog{}
}

// LoadMany 一次读取并验证整个文件，仅返回本企业此次核验涉及的账套。
func LoadMany(tenant uint32, books []int64) (map[int64]Catalog, error) {
	wanted := make(map[string]int64, len(books))
	for _, id := range books {
		if tenant == 0 || id <= 0 {
			return nil, ErrInvalid
		}
		wanted[strconv.FormatInt(id, 10)] = id
	}
	catalogs, err := checkedCatalogs()
	if err != nil {
		return nil, err
	}
	out := make(map[int64]Catalog) // 企业、账套均须匹配。
	for _, cat := range catalogs {
		if id, ok := wanted[cat.BookID]; ok && cat.TenantID == tenant {
			out[id] = cat
		}
	}
	return out, nil
}

// checkedCatalogs 单个或批量加载均核验整个文件，不返回部分已验证内容。
func checkedCatalogs() ([]Catalog, error) {
	catalogs, err := readCatalogs()
	if err != nil || validateCatalogs(catalogs) != nil {
		return nil, ErrInvalid
	}
	return catalogs, nil
}

// ManagerKey 返回当前目录内指定账号的可信人员键。
func (c Catalog) ManagerKey(userID uint32) string {
	// 未登记账号没有可转授管理身份。
	for _, manager := range c.Managers {
		if manager.UserID == userID {
			return manager.PersonKey
		}
	}
	return ""
}
