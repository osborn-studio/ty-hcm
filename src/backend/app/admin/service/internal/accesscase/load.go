// 受控材料只在当前进程内按需读取，禁止错误信息携带原文。
package accesscase

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strconv"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// ErrInvalid 核准文件格式、范围或内容有误时阻断本次读取。
var ErrInvalid = errors.New("访问案例核准资料无效")

// Load 未配置时不提供案例。已指定但缺失或损坏的材料不能视作有效空表。
func Load(tenant uint32, book int64) ([]Case, error) {
	if tenant == 0 || book < 1 {
		return nil, ErrInvalid
	}
	path := os.Getenv("PLAT_ACCESS_CASE_FILE")
	if path == "" {
		return nil, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, ErrInvalid
	}
	defer cleanup.Finish(f.Close)
	// 受控样本总量最多一兆字节，超出直接拒绝，不截断解析。
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit || !scopecatalog.ValidDocument(data) {
		return nil, ErrInvalid
	}
	return selectCases(data, tenant, book)
}

// identity 其他企业或其他账套允许有编号相同的独立案例。
type identity struct {
	tenant uint32 // 企业
	book   int64  // 账套
	id     string // 案例稳定键
}

// selectCases 完整检查整个文件，再保留本次目标账套的合成样例。
func selectCases(data []byte, tenant uint32, book int64) ([]Case, error) {
	var rows []json.RawMessage
	if json.Unmarshal(data, &rows) != nil || rows == nil {
		return nil, ErrInvalid
	}
	seen := map[identity]bool{}
	var selected []Case
	for _, row := range rows {
		c, err := parse(row)
		key := identity{c.TenantID, c.BookID, c.ID}
		if err != nil || seen[key] {
			return nil, ErrInvalid
		}
		seen[key] = true
		if c.TenantID == tenant && c.BookID == book {
			c.State = c.state()
			selected = append(selected, c)
		}
	}
	return selected, nil
}

// parse 核验小驼峰字段名、显式空值与原始账套字符串，禁止同名大小写覆盖。
func parse(raw []byte) (Case, error) {
	var obj map[string]json.RawMessage
	var c Case
	if json.Unmarshal(raw, &obj) != nil || json.Unmarshal(raw, &c) != nil {
		return Case{}, ErrInvalid
	}
	for name, value := range obj {
		if !allowedField(name) || bytes.Equal(value, []byte("null")) {
			return Case{}, ErrInvalid
		}
	}
	var id string
	if json.Unmarshal(obj["bookId"], &id) != nil || id != strconv.FormatInt(c.BookID, 10) || !c.valid() {
		return Case{}, ErrInvalid
	}
	return c, nil
}

// allowedField 案例不能夹带额外的判定结果或权限标记。
func allowedField(name string) bool {
	switch name {
	case "tenantId", "bookId", "id", "title", "itemId", "objectId", "day", "state", "maker", "subject", "text", "filename", "flow", "node", "fields":
		return true
	default:
		return false
	}
}
