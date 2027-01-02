// 由清单和演练结果得出要签的许可。任何一处对不上都不签。
package main

import (
	"errors"
	"time"

	"go-wind-admin/app/admin/service/internal/data/migrations"
)

// 每条原因都告诉签发人下一步该查什么。
var (
	errPublic  = errors.New("安装模式是 public，扩展的函数会算进结构，装不成。请先建独立模式")
	errTenants = errors.New("库里已有企业。本命令只签新库的两步，已有数据的升级要另做恢复演练")
	errDone    = errors.New("库已经装到 0011，不用再签")
	// 旧版的版本号也是 0011，只看版本号会误以为已经装完。
	errOutdated = errors.New("库里是旧版的 0011 结构，和本程序的不一样。升级要另做恢复演练，本命令不签")
	errPartial  = errors.New("库里的结构不完整或不认识，请先查清原因")
	errVersion  = errors.New("部署机、演练和签发用的程序不是同一版，或数据库大版本不同")
	errDrift    = errors.New("目标库现在的结构和演练时不一样")
)

// step 是空库安装的其中一步。
type step struct {
	version string // 装完以后的版本
	title   string // 给签发人看的说明
}

// next 判断这个库下一步该签什么，只认空库和刚完成第一步的库。
func (m manifest) next() (step, error) {
	// 先排除装进 public 和已有业务数据的库。
	switch {
	case m.Schema == "public":
		return step{}, errPublic
	case m.Tenants != 0:
		return step{}, errTenants
	}
	// 每一步只有一个起点，不能跳过，也不能重做。
	switch m.Stage {
	case "EMPTY":
		return step{"0010", "第一步，建全部表和第一批约束（空 → 0010）"}, nil
	case "0010":
		return step{"0011", "第二步，装保护规则（0010 → 0011）"}, nil
	case "0011":
		// 指纹与本程序登记的目标相同才算装完。
		if m.Fingerprint != m.Target {
			return step{}, errOutdated
		}
		return step{}, errDone
	}
	return step{}, errPartial
}

// plan 起点取自清单，终点和恢复结果取自演练，两边对得上才给出许可。
func plan(m manifest, r rehearsal, until time.Time) (migrations.PERPermit, error) {
	s, err := m.next()
	if err != nil {
		return migrations.PERPermit{}, err
	}
	if err = checkRecords(m, r); err != nil {
		return migrations.PERPermit{}, err
	}
	p := migrations.PERPermit{Database: m.Database, Schema: m.Schema, Expires: until.Unix(),
		Fence:    migrations.PERFence{Installer: m.Installer, Retired: m.Retired, Version: s.version, Frozen: true},
		Before:   migrations.PERInventory{Stage: m.Stage, Fingerprint: m.Fingerprint},
		Restored: migrations.PERInventory{Stage: m.Stage, Fingerprint: r.Empty}, Created: r.Created, Installed: r.Installed}
	// 第二步不建表，起点就是第一步的结果。
	if s.version == "0011" {
		p.Restored.Fingerprint, p.Created, p.Installed = r.Installed, r.Installed, r.Guarded
	}
	if p.Before.Fingerprint != p.Restored.Fingerprint {
		return migrations.PERPermit{}, errDrift
	}
	return p, nil
}

// checkRecords 两份记录的种类、名称和程序版本都要对得上。
func checkRecords(m manifest, r rehearsal) error {
	if m.Kind != kindInventory || r.Kind != kindRehearsal || !validNames(m.Retired) || !validNames([]string{m.Database, m.Schema, m.Installer}) {
		return errRecord
	}
	// 标记可以没有，写了就只能是普通名称。
	if m.Mark != "" && !plainName.MatchString(m.Mark) {
		return errRecord
	}
	guard := migrations.PERGuardFingerprint()
	if m.Target != guard || r.Guarded != guard || m.Server/10000 != r.Server/10000 {
		return errVersion
	}
	return nil
}
