// 配置命令调用现有身份、选账和政策事务，不开放监听端口。
package main

import (
 "context"
 "encoding/json"
 "io"
 "log"
 "os"

 "go-wind-admin/app/admin/service/internal/data/ent"
 "go-wind-admin/app/admin/service/internal/directory"
 "go-wind-admin/app/admin/service/internal/localdb"
 "go-wind-admin/app/admin/service/internal/perstore"
 "go-wind-admin/app/admin/service/internal/roles"
)

// configurePersonnel 只记录动作分类，不记录文件路径、内容或登录名。
func configurePersonnel(ctx context.Context, db *localdb.Database) error {
 log.Print("【人事-配置命令】请求={}")
 in, err := readPersonnelConfig(os.Getenv("PLAT_PER_CONFIG_FILE"))
 if err != nil { return err }
 return executePersonnelConfig(ctx, db.Client, in, os.Stdout)
}

// executePersonnelConfig 在身份核验之后复用正式配置事务，禁止文件自报身份。
func executePersonnelConfig(ctx context.Context, db *ent.Client, in personnelConfigInput, out io.Writer) error {
 if in.Operation != "submit" || in.Username == "" || in.BookID <= 0 || in.RequestKey == "" || in.Draft == nil {
  return errPersonnelConfig
 }
 actor, err := personnelConfigLogin(ctx, db, in)
 if err != nil { return err }
 // 所有业务范围、自然人回避和幂等判断仍由原服务在企业锁内完成。
 service := directory.SelfAccess{User: actor, Store: roles.New(db)}
 receipt, err := service.ConfigurePolicy(ctx, in.command())
 if err != nil { return err }
 return json.NewEncoder(out).Encode(receipt)
}

// command 仅转换业务字段，外部文件不能创建已验证账号或权限上下文。
func (in personnelConfigInput) command() directory.PolicyCommand {
 d := in.Draft
 return directory.PolicyCommand{Request: in.RequestKey, Draft: &perstore.PolicyDraft{
  Kind: d.Kind, Key: d.Key, Revision: d.Revision, From: d.From, Until: d.Until, Proof: d.Proof, Spec: d.Spec,
 }}
}
