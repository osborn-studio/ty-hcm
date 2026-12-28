// 逐份清除只传递不可变对象定位及核对结论，不传递证件内容。
package per

// PurgeLocation 已核过的资料去向。某处无该份资料也需核实后才可标记。
type PurgeLocation uint16

// 清除范围包含原文及其衍生去向，排除姓名、工号、任职历史和不可还原标记。
const (
	OriginalSecret    PurgeLocation     = 1 << iota // 原始资料及历史版本
	WorkingDraft                                    // 申请、草稿与退改修订
	ApprovalSnapshot                                // 审批快照及被冻结的引用
	StaffRoster                                     // 名单、名册与工作台
	SearchCache                                     // 搜索索引和缓存
	PhotoReading                                    // 识别内容及提示
	TemporaryUpload                                 // 暂存、分块与孤件
	ImportExport                                    // 批次、错误报告和导出
	FileAttachment                                  // 照片和含证卡信息的附件
	RestrictedNote                                  // 含证卡信息的核实说明
	AuthorizedCopy                                  // 逐人副本及复制到的新单
	RecoveryCopy                                    // 备份中的撤权、隔离和复清依据
	AllPurgeLocations = (1 << iota) - 1             // 任何缺项均禁止物理清除
)

// PurgeScope 只由持锁的业务复核方提供，禁止把请求参数当清除清单。
type PurgeScope struct {
	Certificate bool          // 已核实内容属于证件号码或整组银行卡及相关衍生资料
	Locations   PurgeLocation // 已核对的全部去向
	Verified    bool          // 无最新阻碍且快照外连续事件已核至最新企业水位
	Mixed       bool          // 含他人资料或不同期限内容
	Preserved   bool          // 已按人和字段核清独立副本的权限、期限、摘要及切换结果
	Size        uint64        // 外置密文的已核字节数
}

// Covers 附件、报告及说明须另有内容核实，不扫同表的手机、工资和无关说明。
func (s PurgeScope) Covers(item string) bool {
	switch item {
	case "ID", "CARD", "READING", "ASSET", "REPORT", "REASON":
		return s.Certificate
	}
	return false
}

// Ready 所有去向已核且混件已保全，才能进入删除。
func (s PurgeScope) Ready() bool {
	return s.Certificate && s.Locations == AllPurgeLocations && s.Verified && (!s.Mixed || s.Preserved)
}

// PurgeKey 同一企业、对象和清除代次标识唯一意图，零代次表示尚未封闭底件。
type PurgeKey struct {
	Tenant int64  // 企业
	ID     int64  // 资料行号
	UID    string `json:"-"` // 不变身份
	Item   string // 原登记用途
	Epoch  int32  // 清除代次
}

// PurgeAction 已提交的仓储判定，零值不能触发删除。
type PurgeAction uint8

const (
	PurgeDone  PurgeAction = iota + 1 // 已确认清除
	PurgeSend                         // 仅首次持锁投递
	PurgeCheck                        // 结果未知，只能查原对象
)

// PurgeOrder 仅供内部对象适配器使用，行版本同时区分同一意图下已封止的投递。
type PurgeOrder struct {
	Replay  bool        `json:"-"` // 已提交清除回执的幂等回读
	Key     PurgeKey    `json:"-"` // 唯一删除意图
	Version int64       // 本次投递版本
	Object  string      `json:"-"` // 不可复用版本键
	Digest  string      `json:"-"` // 载体摘要
	Size    uint64      // 载体长度
	Action  PurgeAction // 本次准许操作
}

// PurgeResult 仅信任持锁的删除者给出的确定证据。
type PurgeResult uint8

const (
	PurgeUnknown PurgeResult = iota // 未知、仍在处理或仅查到对象存在
	PurgeAbsent                     // 确认已删或确切版本已不存在
	PurgeRefused                    // 确定未发或遭拒，且此前请求已封止
)

// PurgeSubject 标定持锁盘点对象，状态变化后需重新获取证据。
type PurgeSubject struct {
	Key     PurgeKey // 对象及代次
	Version int64    // 当前行版本
}

// PurgeFinding 每一处独立给出核验结论，未知、重复和无法追溯均不放行。
type PurgeFinding struct {
	Subject  PurgeSubject  // 盘点对象
	Location PurgeLocation // 单一去向
	Result   string        // ABSENT、CLEARED、INDEPENDENT 或待本次清除的原载体
	Proof    string        // 受控证明引用
}
