// 配置人员通过平台原身份链核验；密码只从无回显的管道读取。
package main

import (
 "context"
 "crypto/rand"
 "encoding/base64"
 "io"
 "os"
 "bytes"

 platformcrypto "github.com/tx7do/go-utils/crypto"
 "go-wind-admin/app/admin/service/internal/data/ent"
 "go-wind-admin/app/admin/service/internal/identity"
)

// personnelConfigLogin 使用一次性进程内传输密钥，平台仍验证原账号凭据与选账资格。
func personnelConfigLogin(ctx context.Context, db *ent.Client, in personnelConfigInput) (identity.Actor, error) {
 password, err := personnelConfigPassword()
 if err != nil { return identity.Actor{}, err }
 defer clear(password)
 key := rand.Text()[:16]
 manager := identity.New(db, key)
 manager.EnableBookSelection()
 encoded, err := platformcrypto.AesEncrypt(password, []byte(key), []byte(key))
 if err != nil { return identity.Actor{}, identity.ErrUnauthenticated }
 defer clear(encoded)
 // 密文仅用于调用原平台协议，不输出令牌或口令。
 tokens, err := manager.Login(ctx, in.Username, base64.StdEncoding.EncodeToString(encoded))
 if err != nil { return identity.Actor{}, err }
 tokens, err = manager.SelectBook(ctx, tokens.Access, in.BookID)
 if err != nil { return identity.Actor{}, err }
 return manager.Resolve(ctx, tokens.Access)
}

// personnelConfigPassword 拒绝有回显的终端和磁盘密码文件，调用者须及时清零。
func personnelConfigPassword() ([]byte, error) {
 info, err := os.Stdin.Stat()
 if err != nil || info.Mode()&os.ModeNamedPipe == 0 { return nil, errPersonnelConfig }
 raw, err := io.ReadAll(io.LimitReader(os.Stdin, 74))
 // 平台BCrypt最多接收72字节，管道可附加一个换行。
 if err != nil || len(raw) > 73 { clear(raw); return nil, errPersonnelConfig }
 plain := bytes.TrimSuffix(raw, []byte("\n"))
 if len(plain) == 0 || len(plain) > 72 { clear(raw); return nil, errPersonnelConfig }
 return plain, nil
}
