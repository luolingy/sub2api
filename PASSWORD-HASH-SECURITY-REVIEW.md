# 密码哈希兼容性差异安全审查

**审查范围：** 当前未提交的 New API 密码哈希兼容改动（相对基线 `384bbf8adf98f3541c9d3ffaab2961d7f7d9b6ae`）  
**审查时间：** 2026-12-21   
**审查风险：** 高敏感认证/密码学路径；实现规模小  
**结论：** 条件通过（未发现可利用缺陷；测试通过；上线前需按真实 New API 数据做脱敏哈希兼容抽样验证）

## 摘要

| 严重性 | 发现数 |
|---|---:|
| 严重 / 高 | 0 |
| 中 | 0 |
| 低 / 信息项 | 2 |

- 修改面：2 个已有 Go 文件；新增 1 个实现文件和 1 个测试文件。另有原先存在、与本次无关的 `HANDOFF-NJ-SC.md` 未跟踪文件。
- 测试：目标密码测试通过；完整 `go test ./internal/service -count=1` 通过（188.550s）；`git diff --check` 通过。
- 生产直接调用点：6 个密码验证入口（常规登录、邮箱绑定/验证流程、用户改密、TOTP、Passkey 等）；测试和包装方法合计检索到 16 处 `CheckPassword(` 引用。
- 未改写既有哈希、未修改 New API 数据、未写入或记录明文密码/哈希。

## 变更概览

| 文件 | 变更 | 风险 | 说明 |
|---|---|---|---|
| `backend/internal/service/password_hash.go` | 新增 | 高 | 精确分派 bcrypt 与当前 New API Argon2id 格式；Argon2 参数、编码和输入长度均有硬限制 |
| `backend/internal/service/password_hash_test.go` | 新增 | 中 | 覆盖成功/错误密码、bcrypt 兼容及畸形 Argon2 输入 |
| `backend/internal/service/auth_service.go:1500` | 修改 | 高 | `AuthService.CheckPassword` 改用共享验证器，登录路径因此接受迁移的 Argon2id 哈希 |
| `backend/internal/service/user.go:111` | 修改 | 高 | `User.CheckPassword` 改用共享验证器，覆盖账户密码再验证流程 |

### 基线与历史

- 基线行为在 `AuthService.CheckPassword` 与 `User.CheckPassword` 中直接调用 `bcrypt.CompareHashAndPassword`；本次未删除已有 bcrypt 验证，只把它作为非 Argon2id 哈希的原有路径保留。
- `git blame` 显示原 bcrypt 校验长期存在（`AuthService` 最早由 `642842c29` 引入；`User` 相关代码由 `e5a77853b` 引入）。没有发现本次撤掉既有安全限制或重引入已移除代码。
- 新 API 当前账户密码格式依据官方 `common/account_password.go` 的验证/生成逻辑核实：`$argon2id$v=19$m=19456,t=2,p=1$...$...`，RawStdEncoding 盐 16 字节、密钥 32 字节；旧版 bcrypt 仍走现有验证器。源码：[`QuantumNous/new-api/common/account_password.go`](https://raw.githubusercontent.com/QuantumNous/new-api/main/common/account_password.go)。

## 安全分析与攻击面

### 验证器约束

`backend/internal/service/password_hash.go:36-75`：

1. 仅精确 `$argon2id$` 前缀进入 Argon2id 解析；一旦进入后，畸形或不支持格式直接失败，不会回退成另一种算法。
2. 只接受精确 `v=19` 和 `m=19456,t=2,p=1`，并固定计算 2 轮、19456 KiB、1 线程、32 字节结果；哈希内容不能选择任意内存/迭代参数。
3. 编码哈希最多 256 字节、密码最多 512 字节；Base64 仅接受严格、无填充的标准编码；盐和结果长度固定为 16/32 字节。
4. 结果以 `crypto/subtle.ConstantTimeCompare` 比较。
5. 新密码写入仍由现有 bcrypt `HashPassword`/`SetPassword` 路径产生。成功 Argon2id 登录不会自动重写哈希，避免迁移/回滚期间隐式改变数据。

### 对抗场景

- **攻击者：** 未认证互联网用户，通过常规登录接口提交任意密码；或已认证用户触发需要再次确认密码的功能。
- **恶意哈希输入：** 若迁移错误或数据库被篡改，将超大成本参数、畸形 Base64、错误长度或 Argon2i 注入 `password_hash`，验证器会在计算前拒绝；不会按攻击者指定的参数分配任意 Argon2 资源。普通随机输入走 bcrypt 解析，格式无效时失败。
- **密码猜测：** 仅拥有合法账户的密码哈希不足以登录，仍须给出正确密码；错误密码不通过常量时间结果比较。所有输入最终仍受现有认证路由/账户检查约束。
- **结果：** 在代码差异范围内，没有发现绕过密码验证或降级至弱算法的路径。

## 测试覆盖

新增 `backend/internal/service/password_hash_test.go` 覆盖：

- New API Argon2id 正确密码、错误密码、Unicode 密码，以及 `User.CheckPassword` 和 `AuthService.CheckPassword` 入口；
- 旧 bcrypt 正确/错误密码；
- 错误版本/参数、盐/结果长度、填充 Base64、超长哈希/密码，以及 Argon2i 拒绝。

验证命令与结果：

```text
go test ./internal/service -run 'TestVerifyPasswordHash|TestVerifyNewAPIArgon2idPassword' -count=1
ok github.com/Wei-Shaw/sub2api/internal/service 2.115s

go test ./internal/service -count=1
ok github.com/Wei-Shaw/sub2api/internal/service 188.550s

git diff --check
通过（无输出）
```

## 低风险事项 / 建议

1. **兼容性抽样（发布/迁移前）：** 在隔离环境用脱敏后的 New API 导出样本对照验证；不要把真实密码或完整用户哈希放入日志、工单或报告。当前单测按同一 Argon2 库生成测试哈希，没有固定外部 golden vector。
2. **资源容量：** 每次 Argon2id 校验固定约 19 MiB 内存并执行 2 轮。登录路由已有速率限制；仍建议在目标设备上观察并发认证时的内存/延迟，避免高并发下资源压力。不要为追求兼容而放开参数上限。
3. **迁移边界：** 此改动只解决密码校验格式；不证明 New API 的用户字段、权限、额度单位、API Key、订阅、历史用量等可以直接映射，也不执行数据迁移。

## 最终意见

**条件通过。** 代码路径保持旧 bcrypt 能力并严格支持已核实的 New API Argon2id 参数，畸形输入失败关闭，相关服务测试通过。完成真实但脱敏的哈希抽样与目标机负载验证后，再把该构建用于迁移；本审查不构成对数据模型转换或生产部署的批准。
