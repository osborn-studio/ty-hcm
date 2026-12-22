// Package orgperiod 按企业业务日校验和还原 Holo 组织版本，不读取系统时钟。
package orgperiod

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// 业务错误仅表明失败类别，不向调用方暴露无权节点。
var (
	ErrConflict = errors.New("组织版本、归属或合并目标冲突")
	ErrInvalid  = errors.New("组织字段或业务日期不合法")
	ErrNotFound = errors.New("观察日没有对应组织")
)

// Node 保留平台稳定编号与指定版本的完整业务归属。
type Node struct {
	ID       uint32 // Holo 组织稳定编号
	ParentID uint32 // 父组织编号，仅根节点为零
	LeaderID uint32 // 负责人账号编号
	MergeID  uint32 // 停用时的合并目标编号
	Kind     string // 业务分类，独立于 Holo 通用组织类型
	Brand    string // 独立经营品牌键
	Name     string // 当期组织名称
	Code     string // 企业内的业务编码，保留前导零
	Status   string // 组织状态，ON 启用、OFF 停用
	From     string // 生效首日，包含当天
	Until    string // 失效首日，空值表示长期
	Version  int64  // 业务版本，零表示核准的旧目录基线
}

// boundary 记录同一日切换的节点，先结束旧版再启用新版。
type boundary struct {
	end   []uint32 // 当日起不再生效的编号
	begin []Node   // 当日开始生效的版本
}

// date 严格按公历日期解析，不按服务器时区换算。
func date(day string) bool {
	d, err := time.Parse(time.DateOnly, day)
	return err == nil && d.Year() > 0
}

// checked 拒绝非法文本、状态与空区间，仅在本地副本去掉首尾空白。
func checked(row Node) (Node, error) {
	row.Name = strings.TrimSpace(row.Name)
	row.Code = strings.TrimSpace(row.Code)
	row.Brand = strings.TrimSpace(row.Brand)
	// 历史基线可为零版本，所有平台编号必须为正。
	if row.ID == 0 || row.Version < 0 || row.Status != "ON" && row.Status != "OFF" {
		return Node{}, ErrInvalid
	}
	// 起始日必填，明确截止时至少覆盖一个业务日。
	if !date(row.From) || row.Until != "" && (!date(row.Until) || row.Until <= row.From) {
		return Node{}, ErrInvalid
	}
	// 先校验展示文本，再核对品牌分类。
	if !validText(row.Name, 120) || !validText(row.Code, 64) || !utf8.ValidString(row.Brand) || strings.ContainsRune(row.Brand, 0) {
		return Node{}, ErrInvalid
	}
	if !validKind(row.Kind, row.Brand) {
		return Node{}, ErrInvalid
	}
	return row, nil
}

// validKind 仅独立品牌公司必须声明经营品牌，经营公司及门店在挂接时校验品牌一致性。
func validKind(kind, brand string) bool {
	switch kind {
	case "GROUP", "SINGLE", "COMPANY", "STORE", "DEPARTMENT", "STALL":
		return true
	case "BRAND":
		return brand != ""
	}
	return false
}

// validText 对必填文本按 Unicode 字符计数。
func validText(value string, limit int) bool {
	return value != "" && utf8.ValidString(value) && !strings.ContainsRune(value, 0) && utf8.RuneCountInString(value) <= limit
}

// timeline 只合并同一日的操作，不按整段有效期逐日展开。
type timeline map[string]*boundary

// on 同一天的不同版本共享同一个切换点。
func (events timeline) on(day string) *boundary {
	if events[day] == nil {
		events[day] = &boundary{}
	}
	return events[day]
}

// boundaries 收集所有变更日，只有父节点到期而无新版本时也必须重验。
func boundaries(rows []Node) (map[string]*boundary, error) {
	events := timeline{}
	// 在组织副本上归一化各项输入。
	for _, raw := range rows {
		n, err := checked(raw)
		// 任何格式异常都拒绝整个时间线。
		if err != nil {
			return nil, err
		}
		start := events.on(n.From)
		start.begin = append(start.begin, n)
		// 长期生效不产生截止事件。
		if n.Until != "" {
			end := events.on(n.Until)
			end.end = append(end.end, n.ID)
		}
	}
	return events, nil
}

// advance 一次切换该日全部版本，避免对同日父子变更的中间状态误判。
func (b *boundary) advance(view map[uint32]Node, root uint32) error {
	// 到期版本不再属于当日。
	for _, id := range b.end {
		delete(view, id)
	}
	// 接续版本不能与当日仍生效的同编号记录重叠。
	for _, n := range b.begin {
		if _, exists := view[n.ID]; exists {
			return ErrConflict
		}
		view[n.ID] = n
	}
	return verify(view, root)
}

// Validate 在每个生效日及失效日核对同一棵树，含所有预约版本。
func Validate(rows []Node, root uint32) error {
	// 核准前须指定有效根和至少一条记录。
	if root == 0 || len(rows) == 0 {
		return ErrInvalid
	}
	events, err := boundaries(rows)
	// 格式检查失败时不进入关系判断。
	if err != nil {
		return err
	}
	// 标准日期按字符串顺序与公历先后顺序相同。
	days := slices.Sorted(maps.Keys(events))
	view := map[uint32]Node{}
	// 每次切换只校验当日全部变更完成后的一棵树。
	for _, day := range days {
		// 任何后续父级变更导致的冲突都会拒绝整组申请。
		if err = events[day].advance(view, root); err != nil {
			return err
		}
	}
	return nil
}

// At 按观察日含首不含尾选择唯一版本，保留停用节点及原编号。
func At(rows []Node, root uint32, day string) (map[uint32]Node, error) {
	// 观察日不允许缺省为今天。
	if root == 0 || !date(day) {
		return nil, ErrInvalid
	}
	view, err := active(rows, day)
	// 版本冲突或缺少当日依据时不补用其他日期。
	if err != nil {
		return nil, err
	}
	if len(view) == 0 {
		return nil, ErrNotFound
	}
	// 当日视图也要独立校验，不能假设调用方已核对所有时段。
	if err = verify(view, root); err != nil {
		return nil, err
	}
	return view, nil
}

// active 只保留观察日生效的组织版本。
func active(rows []Node, day string) (map[uint32]Node, error) {
	view := map[uint32]Node{}
	// 不修改调用方原始记录或依赖输入排序。
	for _, raw := range rows {
		n, err := checked(raw)
		// 记录无效时不返回半棵树。
		if err != nil {
			return nil, err
		}
		// 未来和过期记录均不计入。
		if n.From > day || n.Until != "" && n.Until <= day {
			continue
		}
		// 同一日不能靠最后写入决定哪一个版本有效。
		if _, exists := view[n.ID]; exists {
			return nil, ErrConflict
		}
		view[n.ID] = n
	}
	return view, nil
}

// Path 从指定组织按该日父链回到根，断链或成环不返回部分结果。
func Path(view map[uint32]Node, id uint32) ([]uint32, error) {
	// 非法标识和当日不存在的标识分开返回。
	if id == 0 {
		return nil, ErrInvalid
	}
	if _, ok := view[id]; !ok {
		return nil, ErrNotFound
	}
	var path []uint32
	// 逐级回到父节点为零的根组织。
	for id != 0 {
		n, ok := view[id]
		// 父链长度最多等于视图节点数。
		if !ok || n.ID != id || len(path) >= len(view) {
			return nil, ErrConflict
		}
		path = append(path, id)
		id = n.ParentID
	}
	slices.Reverse(path)
	return path, nil
}
