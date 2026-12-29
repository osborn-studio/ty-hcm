// 预检姓名与目录名只在原登记、公司及字段校验均通过后投影。
package service

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"google.golang.org/protobuf/proto"
)

// intakeNames 保持工作簿行序，未获权的行不提交目录键。
func (p *HirePreview) intakeNames(ctx context.Context, tx *ent.Tx, l perstore.Lookup) error {
	keys := make([]data.NameKeys, len(p.lines))
	for i, v := range p.lines {
		if v.visible {
			keys[i] = data.NameKeys{Store: v.row.Values["门店"], Position: v.row.Values["岗位"]}
		}
	}
	var err error
	p.labels, err = data.LoadPersonnelNames(ctx, tx.Client(), data.NameBatch{Tenant: uint32(l.Tenant), Book: l.Book, Day: l.Day, Rows: keys})
	return err
}

// intakeLines 未获权的行只保留原安全提示。
func (p HirePreview) intakeLines() []*api.IntakeLine {
	var rows []*api.IntakeLine
	for i, n := range p.Notices() {
		r := &api.IntakeLine{Row: int32(n.Row), Key: n.Key, State: n.State, NeedSupervisor: n.NeedSupervisor, Shortage: n.Shortage}
		v := p.lines[i]
		if v.visible && i < len(p.labels) {
			r.Name = proto.String(v.row.Values["姓名"])
			r.Start = proto.String(v.row.Values["入职日期"])
			r.Registration = proto.String(v.person.RegKey)
			r.StoreName, r.PositionName = &p.labels[i].Store, &p.labels[i].Position
		}
		rows = append(rows, r)
	}
	return rows
}
