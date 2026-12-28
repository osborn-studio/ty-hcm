// 维护命令沿用平台身份链、选账和自然人绑定；口令仅从无回显管道读取。
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"io"
	"os"
	"strconv"
	"time"

	platformcrypto "github.com/tx7do/go-utils/crypto"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// maintOperator 是输入文件声明的平台登录与选账条件，不包含已核验身份或角色。
type maintOperator struct {
	Username   string // 平台登录名。
	BookID     int64  // 本次选中的账套。
	RequestKey string // 命令请求号，仅用于受控受理与历史关联。
}

// maintActor 是完成平台登录、选账和自然人绑定核验后的操作人。
type maintActor struct {
	UserID       uint32 // 平台账号。
	TenantID     int64  // 所属企业。
	MembershipID uint32 // 当前唯一有效成员。
	BookID       int64  // 当前选中账套。
	BindingID    int64  // 当前生效的自然人绑定。
	PersonKey    string // 绑定原始自然人键。
	PersonRoot   string // 按企业合并事实归并后的自然人键。
}

// accountKey 生成只含平台标识和绑定的历史操作人键。
func (a maintActor) accountKey() string {
	return "u:" + strconv.FormatUint(uint64(a.UserID), 10) + ":m:" + strconv.FormatUint(uint64(a.MembershipID), 10) +
		":b:" + strconv.FormatUint(uint64(a.BindingID), 10)
}

// maintLogin 验证平台账号、口令、选账和当前自然人绑定后才返回操作人。
func maintLogin(ctx context.Context, db *ent.Client, op maintOperator, io maintIO) (maintActor, error) {
	if db == nil || !maintRequestKey(op.RequestKey) || op.Username == "" || op.BookID <= 0 {
		return maintActor{}, errMaintAuth
	}
	password, err := maintPassword(io.In)
	defer clear(password)
	if err != nil {
		return maintActor{}, errMaintAuth
	}
	return maintPlatformLogin(ctx, db, op, password)
}

// maintPlatformLogin 使用一次性进程内传输密钥登录，不输出令牌或口令。
func maintPlatformLogin(ctx context.Context, db *ent.Client, op maintOperator, password []byte) (maintActor, error) {
	key := rand.Text()[:16]
	manager := identity.New(db, key)
	manager.EnableBookSelection()
	encoded, err := platformcrypto.AesEncrypt(password, []byte(key), []byte(key))
	defer clear(encoded)
	if err != nil {
		return maintActor{}, errMaintAuth
	}
	// 原平台协议先登录再选账，明文和密文均不离开本进程。
	tokens, err := manager.Login(ctx, op.Username, base64.StdEncoding.EncodeToString(encoded))
	if err == nil {
		tokens, err = manager.SelectBook(ctx, tokens.Access, op.BookID)
	}
	if err != nil {
		return maintActor{}, errMaintAuth
	}
	actor, err := manager.Resolve(ctx, tokens.Access)
	if err != nil {
		return maintActor{}, errMaintAuth
	}
	return maintResolved(ctx, db, actor, op.BookID)
}

// maintResolved 复核选中账套并取当前唯一自然人绑定与归并后的自然人权。
func maintResolved(ctx context.Context, db *ent.Client, actor identity.Actor, bookID int64) (maintActor, error) {
	if actor.UserID == 0 || actor.TenantID == 0 || actor.MembershipID == 0 || actor.BookID != bookID {
		return maintActor{}, errMaintAuth
	}
	system := viewer.NewSystemViewerContext(ctx)
	rows, err := db.HcmPersonBinding.Query().Where(b.UserID(int64(actor.UserID)), b.EndedAtIsNil(), b.BoundAtLTE(time.Now().UTC())).Limit(2).All(system)
	if err != nil || len(rows) != 1 {
		return maintActor{}, errMaintAuth
	}
	root, err := maintPersonRoot(system, db, int64(actor.TenantID), rows[0].PersonKey)
	if err != nil {
		return maintActor{}, errMaintAuth
	}
	return maintActor{UserID: actor.UserID, TenantID: int64(actor.TenantID), MembershipID: actor.MembershipID,
		BookID: actor.BookID, BindingID: rows[0].ID, PersonKey: rows[0].PersonKey, PersonRoot: root}, nil
}

// maintPassword 拒绝终端和磁盘口令文件，只接受无回显管道输入并及时清零。
func maintPassword(in io.Reader) ([]byte, error) {
	file, ok := in.(*os.File)
	if !ok {
		return nil, errMaintAuth
	}
	info, err := file.Stat()
	if err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		return nil, errMaintAuth
	}
	raw, err := io.ReadAll(io.LimitReader(file, 74))
	// 平台 BCrypt 最多接收 72 字节，管道可附加一个换行。
	if err != nil || len(raw) > 73 {
		clear(raw)
		return nil, errMaintAuth
	}
	plain := bytes.TrimSuffix(raw, []byte("\n"))
	if len(plain) == 0 || len(plain) > 72 {
		clear(raw)
		return nil, errMaintAuth
	}
	return plain, nil
}

// maintAliases 读取企业已核准的人员合并链；结构异常时拒绝继续。
func maintAliases(ctx context.Context, db *ent.Client, tenant int64) (map[string]string, error) {
	merged, err := db.HcmPerPerson.Query().Where(p.TenantID(tenant), p.Or(p.State("MERGED"), p.CanonicalIDNotNil())).
		Select(p.FieldPersonKey, p.FieldCanonicalID, p.FieldState).All(ctx)
	if err != nil {
		return nil, errMaintAuth
	}
	ids, err := maintMergedIDs(merged)
	if err != nil || len(merged) == 0 {
		return nil, err
	}
	// 目标人员不必是平台账号，按标识批量读取。
	targets, err := db.HcmPerPerson.Query().Where(p.TenantID(tenant), p.IDIn(ids...)).Select(p.FieldID, p.FieldPersonKey).All(ctx)
	if err != nil {
		return nil, errMaintAuth
	}
	return maintAliasMap(merged, targets)
}

// maintMergedIDs 核对归并记录并返回保留人标识集合。
func maintMergedIDs(merged []*ent.HcmPerPerson) ([]int64, error) {
	ids := make([]int64, 0, len(merged))
	for _, row := range merged {
		// 缺少保留人编号的归并不回退旧键。
		if row.State != "MERGED" || row.CanonicalID == nil {
			return nil, errMaintAuth
		}
		ids = append(ids, *row.CanonicalID)
	}
	return ids, nil
}

// maintAliasMap 建立旧自然人键到保留人键的完整映射，目标缺失即拒绝。
func maintAliasMap(merged, targets []*ent.HcmPerPerson) (map[string]string, error) {
	names := make(map[int64]string, len(targets))
	for _, row := range targets {
		names[row.ID] = row.PersonKey
	}
	// 每条归并都必须指向有效且非空的自然人。
	out := make(map[string]string, len(merged))
	for _, row := range merged {
		name, ok := names[*row.CanonicalID]
		if !ok || name == "" {
			return nil, errMaintAuth
		}
		out[row.PersonKey] = name
	}
	return out, nil
}

// maintPersonRoot 按已核准合并链归并自然人，链断或循环时返回空拒绝。
func maintPersonRoot(ctx context.Context, db *ent.Client, tenant int64, key string) (string, error) {
	if key == "" {
		return "", errMaintAuth
	}
	aliases, err := maintAliases(ctx, db, tenant)
	if err != nil {
		return "", errMaintAuth
	}
	root := perstore.PolicyPerson(key, aliases)
	if root == "" {
		return "", errMaintAuth
	}
	return root, nil
}
