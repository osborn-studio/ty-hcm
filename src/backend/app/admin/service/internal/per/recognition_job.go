// 识别任务只传递定位和版本，不在调度队列保留照片或填写值。
package per

import "regexp"

// PhotoRequest 来自已核的业务请求，单据、修订、代次共同定位本次任务。
type PhotoRequest struct {
	PhotoVersion        // 照片和关联字段依据
	Tenant       int64  // 企业
	Book         int64  // 业务账套
	Revision     int64  // 当前修订
	Generation   int32  // 当前字段核验代次
	Engine       string // 服务端固定的引擎版本
}

// engineCode 阻止通过版本指定网络地址或文件位置。
var engineCode = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$")

// Valid 拒绝缺少来源版本、身份范围或资料依据的任务。
func (j PhotoRequest) Valid() bool {
	return j.PhotoVersion.Valid() && j.Tenant > 0 && j.Book > 0 && j.Revision > 0 && j.Generation > 0 && engineCode.MatchString(j.Engine)
}

// PhotoLease 仅是有时限的领取版本，实际读取和采纳都须再次核验。
type PhotoLease struct {
	Job     PhotoRequest // 已锁定的输入版本
	ID      int64        // 识别任务编号
	Version int64        // 领取代次
	Manual  bool         // 仅允许人工
}
