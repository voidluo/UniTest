# 规则语法

一个 JSON 文件对应一个业务域，`rules/` 下的所有 `*.json` 会被自动加载，按文件名排序。

## 文件结构

```json
{
  "domain": "device",
  "title": "设备",
  "cases": [ /* 用例数组 */ ]
}
```

| 字段 | 说明 |
|---|---|
| `domain` | 域名（英文标识），用于左栏筛选，省略时取文件名 |
| `title` | 显示名称 |
| `cases` | 用例数组 |

## 用例

```json
{
  "id": "DEV-01",
  "name": "设备列表可获取",
  "level": "P0",
  "kind": "API",
  "steps": [ /* 步骤数组 */ ],
  "destructive": false,
  "cleanup": [ /* 仅失败时执行的回收步骤 */ ]
}
```

| 字段 | 必填 | 说明 |
|---|---|---|
| `id` | 是 | 唯一编号，结果按此回写 |
| `name` | 是 | 用例名称 |
| `level` | 否 | `P0` / `P1` / `P2`，默认 `P1`；`P0 冒烟`模式只跑 `P0` |
| `kind` | 否 | 通道标识，默认 `API`；设备侧用例写 `ADB`（仅用于展示） |
| `steps` | 是 | 按顺序执行，任一失败即中止 |
| `destructive` | 否 | 标记会产生写操作的用例；勾选「跳过破坏性用例」时整体跳过 |
| `cleanup` | 否 | **只在用例失败时执行**，用于回收中途创建的数据 |

## 步骤

一步可以是 HTTP 请求，也可以是设备 shell，二选一。

### HTTP 步骤

```json
{
  "name": "第一页",
  "request": {
    "method": "GET",
    "path": "/mdm/devices",
    "query": { "limit": "2", "offset": "0" },
    "body": { "deviceIds": "${userId}" },
    "auth": "none",
    "expectStatus": 400
  },
  "save": { "firstId": "rows[0].deviceId" },
  "assert": [
    { "path": "total", "op": "gt", "value": 1, "msg": "设备不足 2 台，无法校验翻页" }
  ]
}
```

| 字段 | 说明 |
|---|---|
| `method` | `GET` / `POST` / `PUT` / `DELETE`，默认 `GET` |
| `path` | 相对管理台的路径，如 `/mdm/devices`，支持 `${var}` |
| `query` | 查询参数，值支持 `${var}` |
| `body` | 请求体（对象/数组），内部字符串支持 `${var}` |
| `auth` | 填 `none` 表示**不带**登录令牌（用于验证未授权拒绝） |
| `expectStatus` | 期望的失败状态码；命中则视为该步骤成功，用于「删除后查询应 400」这类负向断言 |

### 设备步骤

```json
{
  "adb": { "shell": "getprop ro.product.model", "timeout": 15 },
  "assert": [
    { "path": "output", "op": "not_empty", "msg": "读不到设备型号" }
  ]
}
```

`shell` 在目标设备上执行 `adb -s <serial> shell <cmd>`，执行结果包装成如下对象供断言：

| 路径 | 类型 | 说明 |
|---|---|---|
| `output` | string | 命令输出（stdout + stderr 合并，已清洗换行符） |
| `command` | string | 实际执行的命令 |
| `exitCode` | number | `0` 表示成功，`1` 表示命令返回非零 |
| `error` | string | 非零退出时的错误信息 |

> 命令返回非零**不会**直接判定失败——像 `grep` 无匹配这类情况输出仍有意义，交给断言决定。
> 若用例含设备步骤但没有可用设备，整条用例标记为「跳过」而不是失败。

### 保存变量

```json
"save": { "firstId": "rows[0].deviceId", "code": "status" }
```

- 值是一个 JSON 路径，支持 `a.b[0].c` 形式
- 特殊路径 `status` 取 HTTP 状态码
- 保存的变量可在后续步骤用 `${firstId}` 引用（path、query、body 中都生效）

### 内置变量

| 变量 | 说明 |
|---|---|
| `${__uniq}` | 每条用例运行时生成的唯一串（毫秒时间戳 + 原子计数），用于创建不重名的临时对象，如 `utas_${__uniq}` |

## 断言

```json
{ "path": "rows[0].status", "op": "eq", "value": 1, "msg": "首条设备状态异常" }
```

- `path`：JSON 路径；`status` 表示 HTTP 状态码
- `msg`：失败时的提示，会带上实际值与期望值
- 期望值支持 `${var}`

| 算子 | 说明 |
|---|---|
| `eq` / 省略 | 相等（数字与数字字符串可互比） |
| `ne` | 不等 |
| `gt` `gte` `lt` `lte` | 数值比较 |
| `len_eq` `len_gt` `len_gte` `len_lt` | 数组或字符串长度比较 |
| `not_empty` | 非空（`null`、`""`、空数组均视为空） |
| `contains` | 字符串包含（仅对字符串生效） |
| `in` | 值在给定数组中，`value` 必须是数组 |
| `not_exists` | 字段不存在 |

## 完整示例

### 分页校验（借变量比对唯一值）

```json
{
  "id": "DEV-02",
  "name": "分页参数生效",
  "level": "P0",
  "steps": [
    {
      "name": "第一页",
      "request": { "method": "GET", "path": "/mdm/devices", "query": { "limit": "2", "offset": "0" } },
      "save": { "firstId": "rows[0].deviceId" }
    },
    {
      "name": "第二页",
      "request": { "method": "GET", "path": "/mdm/devices", "query": { "limit": "2", "offset": "1" } },
      "assert": [
        { "path": "rows[0].deviceId", "op": "ne", "value": "${firstId}", "msg": "翻页后首条相同，分页可能未生效" }
      ]
    }
  ]
}
```

### 带回收的写操作用例

```json
{
  "id": "USR-09",
  "name": "删除用户后不可再查询",
  "level": "P1",
  "destructive": true,
  "steps": [
    {
      "name": "创建临时用户",
      "request": {
        "method": "POST",
        "path": "/mdm/users",
        "body": { "loginId": "utas_${__uniq}", "name": "自动测试账号", "password": "***", "groupId": 1 }
      },
      "save": { "newUserId": "userId" }
    },
    {
      "name": "删除",
      "request": { "method": "DELETE", "path": "/mdm/users", "body": { "userIds": "${newUserId}" } },
      "assert": [{ "path": "status", "op": "eq", "value": 200 }]
    },
    {
      "name": "删除后复查应查不到",
      "request": { "method": "GET", "path": "/mdm/users/${newUserId}", "expectStatus": 400 },
      "assert": [{ "path": "status", "op": "eq", "value": 400, "msg": "删除后仍能查到" }]
    }
  ],
  "cleanup": [
    {
      "name": "兜底清理",
      "request": { "method": "DELETE", "path": "/mdm/users", "body": { "userIds": "${newUserId}" } }
    }
  ]
}
```

要点：

1. 账号名带 `${__uniq}`，每次运行都不同，不会撞名
2. 成功路径自己收尾删除；`cleanup` 只在失败时兜底，避免重复删除报错
3. 复查用 `expectStatus: 400`，否则「资源已不存在」会被当成用例失败

## 编写建议

1. **只断言实测存在的字段**。返回 `null` 的字段（如部分设备的 `model`）不要写 `not_empty`，否则必然失败。
2. **分页比对用唯一 id**。日志类数据同一设备可能连续多条，比 `deviceName` 会误判。
3. **写操作用例必须能自清理**，并打上 `destructive` 标记。
4. **优先只读**。能用查询证明的事情，不要用创建/删除去证明。
