// 工号受理失败按办理依据分类，供服务层映射文案，不携带内部行号。
package perstore

import "errors"

var (
	// ErrNumberHoldMissing 原修订尚无受理预留。
	ErrNumberHoldMissing = errors.New("本单没有工号预留")
	// ErrStaffOwnerMissing 原工号归属尚未核清。
	ErrStaffOwnerMissing = errors.New("工号待核实")
	// ErrNumberWaiting 旧申请须先补留，不能让新单插队。
	ErrNumberWaiting = errors.New("旧单优先补留工号")
	// ErrSeriesSuspended 上限尚在核实，不能直接认定真实用尽。
	ErrSeriesSuspended = errors.New("公司工号暂停发放")
)
