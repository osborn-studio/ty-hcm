package data

import (
	"context"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	entCrud "github.com/tx7do/go-crud/entgo"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	hearingtestV1 "go-wind-admin/api/gen/go/hearingtest/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/tsttestcomboitem"
)

// TstTestComboItemRepo 测试组合条目挂载仓储。
// 挂载行仅"引用+顺序"无独立 DTO 消息,直接操作 ent 实体,组装在 service 层;
// 全量替换 ReplaceByComboIDInTx 为核心方法(设计文档 §2.3 五步事务的③④步)。
type TstTestComboItemRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper
}

// NewTstTestComboItemRepo 构造组合条目挂载仓储。
func NewTstTestComboItemRepo(ctx *bootstrap.Context, entClient *entCrud.EntClient[*ent.Client]) *TstTestComboItemRepo {
	return &TstTestComboItemRepo{
		log:       ctx.NewLoggerHelper("tst/test-combo-item/repo/admin-service"),
		entClient: entClient,
	}
}

// ListByComboID 按组合取挂载行(sort_order 升序=医生录入顺序)。
func (r *TstTestComboItemRepo) ListByComboID(ctx context.Context, comboID uint32) ([]*ent.TstTestComboItem, error) {
	rows, err := r.entClient.Client().TstTestComboItem.Query().
		Where(tsttestcomboitem.ComboIDEQ(comboID)).
		Order(ent.Asc(tsttestcomboitem.FieldSortOrder)).
		All(ctx)
	if err != nil {
		r.log.Errorf("query combo items failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query combo items failed")
	}
	return rows, nil
}

// ListByComboIDInTx 事务内按组合取挂载行(全量替换的增量启用校验读当前挂载集)。
func (r *TstTestComboItemRepo) ListByComboIDInTx(ctx context.Context, tx *ent.Tx, comboID uint32) ([]*ent.TstTestComboItem, error) {
	rows, err := tx.TstTestComboItem.Query().
		Where(tsttestcomboitem.ComboIDEQ(comboID)).
		Order(ent.Asc(tsttestcomboitem.FieldSortOrder)).
		All(ctx)
	if err != nil {
		r.log.Errorf("query combo items(tx) failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query combo items failed")
	}
	return rows, nil
}

// bulkCreateInTx 事务内批量插入挂载行(DRY:全量替换与深拷贝复用)。
func (r *TstTestComboItemRepo) bulkCreateInTx(ctx context.Context, tx *ent.Tx, comboID uint32, items []*hearingtestV1.ReplaceComboItemInput, operatorID uint32) error {
	if len(items) == 0 {
		return nil
	}
	bulk := make([]*ent.TstTestComboItemCreate, 0, len(items))
	// 逐项组装挂载行(combo_id+条目+顺序+操作人)
	for _, it := range items {
		bulk = append(bulk, tx.TstTestComboItem.Create().
			SetComboID(comboID).
			SetTestItemID(it.GetTestItemId()).
			SetSortOrder(it.GetSortOrder()).
			SetCreatedBy(operatorID).
			SetCreatedAt(time.Now()))
	}
	if err := tx.TstTestComboItem.CreateBulk(bulk...).Exec(ctx); err != nil {
		r.log.Errorf("bulk insert combo items failed: %s", err.Error())
		// 唯一索引(combo_id,test_item_id)兜底 → 409
		return toConflictOr500(err, "组合内存在重复条目", "insert combo items failed")
	}
	return nil
}

// ReplaceByComboIDInTx 事务内全量替换组合挂载(先清后插;版本 bump 由 combo repo 负责)。
func (r *TstTestComboItemRepo) ReplaceByComboIDInTx(ctx context.Context, tx *ent.Tx, comboID uint32, items []*hearingtestV1.ReplaceComboItemInput, operatorID uint32) error {
	// 先清空当前挂载集
	if _, err := tx.TstTestComboItem.Delete().
		Where(tsttestcomboitem.ComboIDEQ(comboID)).
		Exec(ctx); err != nil {
		r.log.Errorf("clear combo items failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("replace combo items failed")
	}
	// 再批量插入新集
	return r.bulkCreateInTx(ctx, tx, comboID, items, operatorID)
}

// CopyItemsInTx 事务内把源组合挂载全量复制到新组合(模板转存/派生/复制深拷贝)。
func (r *TstTestComboItemRepo) CopyItemsInTx(ctx context.Context, tx *ent.Tx, fromComboID, toComboID, operatorID uint32) error {
	// 读源组合挂载(事务内一致视图)
	rows, err := r.ListByComboIDInTx(ctx, tx, fromComboID)
	if err != nil {
		return err
	}
	// 转换为插入输入并批量写入(sort_order 为 mixin 指针字段,空值按 0 处理)
	items := make([]*hearingtestV1.ReplaceComboItemInput, 0, len(rows))
	for _, row := range rows {
		var sortOrder uint32
		if row.SortOrder != nil {
			sortOrder = *row.SortOrder
		}
		items = append(items, &hearingtestV1.ReplaceComboItemInput{
			TestItemId: row.TestItemID,
			SortOrder:  sortOrder,
		})
	}
	return r.bulkCreateInTx(ctx, tx, toComboID, items, operatorID)
}

// DeleteByComboIDsInTx 事务内按组合批量清理挂载(组合删除的 service 级联,设计决策 D-1)。
func (r *TstTestComboItemRepo) DeleteByComboIDsInTx(ctx context.Context, tx *ent.Tx, comboIDs []uint32) error {
	if len(comboIDs) == 0 {
		return nil
	}
	if _, err := tx.TstTestComboItem.Delete().
		Where(tsttestcomboitem.ComboIDIn(comboIDs...)).
		Exec(ctx); err != nil {
		r.log.Errorf("delete combo items by combos failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("delete combo items failed")
	}
	return nil
}

// CountByComboID 统计组合挂载条目数(发布前置校验)。
func (r *TstTestComboItemRepo) CountByComboID(ctx context.Context, comboID uint32) (int, error) {
	count, err := r.entClient.Client().TstTestComboItem.Query().
		Where(tsttestcomboitem.ComboIDEQ(comboID)).
		Count(ctx)
	if err != nil {
		r.log.Errorf("count combo items failed: %s", err.Error())
		return 0, adminV1.ErrorInternalServerError("count combo items failed")
	}
	return count, nil
}
