# 管理台接口笔记

对接过程中实测确认的接口行为与坑位，供后续扩展用例参考。
文中 `{host}` 代表管理台地址，所有路径前缀为 `/mdm`。

## 登录

```
1. GET  /mdm/settings/personality/loginPageInfo?tenantId={tenant}&webToken={rsa("固定串")}
   → { randomKey, randomVal }

2. POST /mdm/login  (form)
   loginId / tenantId / randomKey / password = RSA_PKCS1v15(randomVal + 明文密码)
   → { accessToken }   # HS512 JWT

3. 后续请求头：Authorization: Bearer {accessToken}
```

- 公钥优先从 `/js/common/util.js` 动态读取，失败时用内置兜底公钥
- 部分部署的 WAF 对非浏览器 UA 直接返回 404，请求需伪装成管理台自身的 UA
- 连续登录失败会返回 `errorCode 167` 并锁定 IP

## 业务接口

| 资源 | 路径 | 备注 |
|---|---|---|
| 设备列表 | `GET /devices?limit&offset` | 单页上限 50；`limit` 生效 |
| 用户列表 | `GET /users?groupId&limit&offset` | **必须带 groupId** |
| 用户详情 | `GET /users/{id}` | 不存在时 400 + `errorCode 116` |
| 创建用户 | `POST /users` | 返回 `{userId}` |
| 更新用户 | `PUT /users/{id}` | 传 `id/loginId/name/groupId/userType/type` 即可改组归属 |
| 删除用户 | `DELETE /users` | body `{userIds:"1,2"}`，200 空响应体 |
| 组织详情 | `GET /groups/{id}` | |
| 创建组织 | `POST /groups` | body `{name,parentId,descr}` → `{groupId}` |
| 删除组织 | `DELETE /groups/{id}` | **必须带 JSON body（空对象 `{}` 也要带）**，否则一直 400 |
| 策略列表 | `GET /policies?limit&offset` | 带 `platformType` 字段 |
| 策略下发 | `POST /policies/{policyId}/distribution` | body `{deviceIds:"..."}` → `{taskName}` |
| 设备已收策略 | `GET /devices/{deviceId}/policies` | **只读**，POST/PUT 均 405 |
| 应用列表 | `GET /apps/app` | |
| 应用分类 | `GET /apps/category` | |
| 应用日志 | `GET /logs/appLog` | |
| 调试日志 | `GET /logs/debugLog` | |
| 报表定义 | `GET /reports` | |
| 报表数据 | `GET /reports/{reportId}/data` | |
| 标签 | `GET /labels/{groupId}/all` | |
| 授权信息 | `GET /settings/license` | 含 `deviceCount` / `currentCount` / `countDownDays` |
| 签名证书 | `GET /certificate` | |

## 设备指令

均以 `PUT /devices/commands/{action}` 下发：

```
deviceRefresh        ring              sendMessage        lock
dominationScreen     dominationScreenRelieve
eraseData            eliminateDevice   passwordClean      markMissing
uploadLog            regionSwitch      screenshotORphotograph
simCardOper          shutdown          reboot             formatTF
```

## 关键坑位

### 1. 擦除类型（务必注意）

后台前端常量的取值：

```
WIPE_DATA: { ALL_DATA:"25", ENTERPRISE_ONLY:"26", SAVE_USER_DATA:"27", ERASE_USER_DATA:"28" }
```

- `25` = 擦除全部数据 = **恢复出厂**
- `26` = 仅擦除企业数据（本工具只实现这个）

实测 `eraseDataType=26` 的效果：**解除 DO、清除企业数据、不重启、个人应用全部保留**。

### 2. 服务端不校验策略与设备的平台

把 iOS 策略下发到 Android 设备，接口返回 **200 成功**，但设备侧策略列表里不会出现——
属于静默失败。平台校验必须由客户端自己做。

平台类型对照（与后台 `DEVICE_TYPE` 一致）：

| 平台 | 值 |
|---|---|
| Android | 1 |
| iOS | 2 |
| Windows | 5 |
| macOS | 7 |
| HarmonyOS | 9 |

### 3. `errorCode` 语义容易误判

| 码 | 实际含义 |
|---|---|
| `112` | 多数情况是路径被当成 id 解析（类型不符），**不代表接口存在但缺参数** |
| `116` | 资源不存在（如查不存在的用户） |
| `426` | 设备状态不允许该操作 |
| `803` | 策略无法下发——多为**归属/权限**问题（不能用别人的策略），不是「策略不存在」 |
| `167` | 登录失败次数过多，IP 被锁 |

判断接口是否存在，看 **HTTP 404 vs 405** 更可靠，不要只看业务码。

### 4. 列表接口普遍不支持按业务字段过滤

实测 `devices?loginId=`、`devices?deviceName=`、`users?loginId=` 都会被忽略，返回全量。
需要按字段筛选时，只能取回列表后在客户端遍历匹配。

### 5. 前端登录态与 API token 是两套

- 业务接口只认 `Authorization: Bearer {accessToken}`
- 后台页面用的是 `sessionStorage.token`（没有就跳登录页）
- `JSESSIONID` 对业务接口无效（带它请求会 401）

### 6. 后台有前端反调试

`/html/index.html` 引入了 `disable-devtool`，配置形如：

```js
DisableDevtool({ url: "/html/forbidden.html", md5: "<md5 串>" })
```

放行条件是 `getQueryString("ddtk") === md5`，即 URL 参数 `ddtk` 要传**md5 串本身**。
该机制在自动化环境（headless / CDP 接管）下仍会被拦截，后台 UI 的自动化操作不可行，
需要走接口。
