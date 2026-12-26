// 局部变更只撤回相关结论，原记录留存供追溯。
package service

import (
	"time"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// validDates 有效期按当地自然日比较，不用设备时区换算。
func (v EntryVerification) validDates() bool {
	_, start := time.Parse(time.DateOnly, v.Start)
	_, end := time.Parse(time.DateOnly, v.ValidThrough)
	return start == nil && end == nil
}

// Expired 证件到期当天仍有效。
func (v EntryVerification) Expired() bool {
	return v.validDates() && v.ValidThrough < v.Start
}

// Reschedule 仅处理未送审的安排变更，已批改期还须走独立流程。
func (v *EntryVerification) Reschedule(day string) error {
	if _, err := time.Parse(time.DateOnly, day); err != nil || day == v.Start {
		return roles.ErrInvalid
	}
	if err := v.Changed([]string{"start"}); err != nil {
		return err
	}
	v.Start = day
	return nil
}

// Changed 按核准后的实际变更字段提升代次；审批中先撤回，批准后不改原稿。
func (v *EntryVerification) Changed(keys []string) error {
	if v.Stage != "VERIFY" && v.Stage != "RETURNED" && v.Stage != "FILL" && v.Stage != "SUPPLEMENT" {
		return roles.ErrConflict
	}
	fields, match, err := per.EntryRecheck(keys)
	if err != nil {
		return err
	}
	// 仅旧证据失效，不能清除未决争议。
	v.invalidate(fields)
	v.resetAnswer(fields)
	if match {
		v.DuplicateClear = false
	}
	v.Version++
	return nil
}

// invalidate 未受影响项保留原经办、时间和核验依据。
func (v *EntryVerification) invalidate(fields []string) {
	if v.Generations == nil {
		v.Generations = map[string]int32{}
	}
	for _, key := range fields {
		v.Generations[key] = v.generation(key) + 1
		delete(v.Results, key)
	}
}
