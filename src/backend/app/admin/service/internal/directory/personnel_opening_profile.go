// 首位员工的姓名、手机、证件和工资卡共用正式现值和按工作授权的资料用途。
package directory

import (
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// openingDate 不把启用日当成真实入职日，原册工作保留独立业务来源。
func (x *openingSession) openingDate(emp int64) error {
	v := x.row.Values
	day, err := time.Parse(time.DateOnly, v["入职日期"])
	if err != nil {
		return err
	}
	return x.Tx.HcmPerEmployment.UpdateOneID(emp).SetHiredOn(day).SetEpisodeKey(x.origin).Exec(x.ctx)
}

// openingProfile 只补齐计划列明的共用资料，不覆盖既有姓名、手机或工资卡。
func (x *openingSession) openingProfile(id int64, add perstore.OpeningProfile, uses []data.ProfileUse) error {
	if len(uses) == 0 || id <= 0 || add == (perstore.OpeningProfile{}) {
		return roles.ErrInvalid
	}
	a := data.ProfileAdoption{Keys: x.vault.Keys, Tenant: x.lookup.Tenant, Person: id, Revision: &x.rev.ID, Command: x.command.ID, At: x.Now, Uses: uses}
	if err := x.profileFields(a, add); err != nil {
		return err
	}
	return x.openingCard(a, add)
}

// profileFields 按计划补齐缺失的姓名、手机和证件，不把空项当清除。
func (x *openingSession) profileFields(a data.ProfileAdoption, add perstore.OpeningProfile) error {
	v := x.row.Values
	// 只补计划确认缺失的字段，已有值保持不动。
	if add.Name != "" {
		if err := x.openingField(a, "NAME", []byte(v["姓名"])); err != nil {
			return err
		}
	}
	// 手机号和证件分别按现用途写入。
	if add.Phone != "" {
		if err := x.openingField(a, "PHONE", []byte(v["手机号"])); err != nil {
			return err
		}
	}
	if add.Document != "" {
		if err := x.openingField(a, "ID", []byte(v["证件号码"])); err != nil {
			return err
		}
	}
	return nil
}

// openingCard 仅在计划确需补卡时写入规范银行卡密文。
func (x *openingSession) openingCard(a data.ProfileAdoption, add perstore.OpeningProfile) error {
	if add.Card == "" {
		return nil
	}
	v := x.row.Values
	c, err := per.NewPayCard(v["姓名"], v["开户银行"], v["银行卡号"])
	if err != nil {
		return err
	}
	raw, err := json.Marshal(map[string]string{"name": c.Bank, "number": c.Number})
	if err != nil {
		return err
	}
	return x.openingField(a, "CARD", raw)
}

// openingField 密文、现值与本工作用途在本次核对事务内完成。
func (x *openingSession) openingField(a data.ProfileAdoption, item string, plain []byte) error {
	defer clear(plain)
	u := data.SecretUse{Tenant: a.Tenant, Book: x.lookup.Book, Command: a.Command, Case: x.rev.CaseID, Person: a.Person, Company: x.post.EmployerKey, Subject: x.frozen.Subject, Scope: fmt.Sprintf("opening:%d:%s", x.rev.ID, item)}
	w := data.SecretWrite{Use: u, Item: item, Plain: plain}
	if item == "ID" {
		w.Kind = per.DocumentKind(x.row.Values["证件类型"])
	}
	ref, err := x.vault.Write(x.ctx, x.Tx, w)
	if err != nil {
		return err
	}
	a.Secret, a.Field = ref.ID, item
	_, err = data.AdoptProfile(x.ctx, x.Tx, a)

	return err
}
