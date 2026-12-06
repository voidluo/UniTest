# 架构说明

## 整体形态

单文件 Windows 桌面程序：`UniTest.exe` 内含全部资源（前端页面、platform-tools），
启动后在本机 `127.0.0.1` 的随机端口起一个 HTTP 服务，再用 WebView2 打开它。

```
┌─────────────────────────────────────────────────────┐
│  原生窗口（Win32 + WebView2）                        │
│  ┌───────────────────────────────────────────────┐  │
│  │  内嵌前端（HTML/JS，来自 cmd/utest-ui/web）    │  │
│  └───────────────┬───────────────────────────────┘  │
│                  │ fetch /api/*（同源，仅本机）       │
│  ┌───────────────▼───────────────────────────────┐  │
│  │  Go HTTP 服务（net/http，127.0.0.1:随机端口）  │  │
│  └──┬─────────────┬──────────────┬───────────────┘  │
└─────┼─────────────┼──────────────┼──────────────────┘
      │             │              │
      ▼             ▼              ▼
  internal/mdm   internal/rules  internal/adbx
  （管理台 API）  （规则引擎）     （adb 子进程）
```

## 技术选型

| 决策 | 选择 | 原因 |
|---|---|---|
| 语言 | Go | 单文件产出、零运行时依赖、交叉编译方便 |
| 界面 | WebView2（`jchv/go-webview2`） | 纯 Go 绑定，**不需要 cgo、不需要额外 DLL**；能完整实现三栏卡片式布局 |
| 不用 Wails | — | 需要 Node 构建链，交付物变重；本项目的界面是内嵌静态资源，不需要前端工程化 |
| 不用 walk | — | Win32 原生控件做不出自绘开关、卡片、色彩徽章，视觉与交互受限 |
| 不用浏览器跳转 | — | 现场要求「软件本体 + 独立窗口」，不接受弹出系统浏览器 |
| 报告 | 手写 OOXML | 避免引入 `excelize` 等大依赖，体积可控（约 200 行） |
| adb | 内置 platform-tools 最小集 | 现场机器普遍没装 Android SDK，打包后双击即用 |

体积参考：不含 platform-tools 约 7.5 MB，内置 adb 后约 11 MB。

## 进程内模块

| 模块 | 职责 | 关键点 |
|---|---|---|
| `main.go` | 创建窗口、启动服务、按屏幕工作区决定窗口尺寸、限制最小尺寸 | 子类化窗口过程拦截 `WM_GETMINMAXINFO` |
| `server.go` | 路由与 JSON 接口 | 只监听 `127.0.0.1`，不对外暴露 |
| `app.go` | 运行时状态、规则加载、域与用例筛选、日志环形缓冲 | 所有共享状态由一把 `sync.Mutex` 保护 |
| `exec.go` | 用例执行、暂停/停止/重置、结果回写 | 串行执行；暂停在用例之间生效 |
| `precheck.go` | 设备就绪检查链（六项） | 每项返回 `ok/detail/hint`，`blocked` 指出卡点 |
| `policy.go` | 策略列表、平台映射、下发 | 平台不一致直接拒绝，不调接口 |
| `wipe.go` | 企业数据擦除 | 类型常量硬编码，接口不接受类型参数 |
| `templates.go` | 模板读写 | 内置模板在代码里，自定义落盘 `templates/*.json` |
| `xlsx.go` | 报告导出 | `archive/zip` 手写 OOXML，inlineStr + styles |

外部包：

| 模块 | 职责 |
|---|---|
| `internal/mdm` | 管理台客户端：RSA 登录、token 管理、请求封装、错误码映射 |
| `internal/rules` | 规则解析与执行：步骤分发（HTTP / ADB）、断言算子、变量替换 |
| `internal/adbx` | ADB 封装：定位与释放 platform-tools、无黑框执行、设备属性采集 |

## 执行流

```
前端点「运行」
   → POST /api/run（mode/domain/filter/sw/device）
   → 按条件筛出目标用例
   → 后台 goroutine 串行执行：
        每条用例 → Runner.Run(case)
          ├─ 有 adb 步骤且无设备 → ErrSkip（跳过，不记失败）
          ├─ 标记 destructive 且开关打开 → ErrSkip
          └─ 逐步执行 request / adb，断言，写回结果
   → 前端每 500ms 轮询 /api/state 刷新表格与日志
   → 结束后若开启「自动导出」则生成 xlsx
```

## 接口清单

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/state` | 用例、统计、日志、模板、配置、进度 |
| GET/POST | `/api/config` | 读取 / 保存连接配置 |
| POST | `/api/config/test` | 复现登录链验证凭据，只探测不改数据 |
| POST | `/api/reload` | 重载规则与模板 |
| POST | `/api/run` | 启动执行 |
| GET | `/api/run/status` | 进度轮询 |
| POST | `/api/pause` `/api/stop` `/api/reset` | 暂停 / 停止 / 重置 |
| GET | `/api/templates` `POST` 同路径 | 模板列表 / 保存 |
| POST | `/api/templates/delete` | 删除模板 |
| GET | `/api/export` | 导出 xlsx |
| GET | `/api/adb/status` | adb 路径、版本、可用性 |
| POST | `/api/adb/restart` | 重启 adb server |
| GET | `/api/devices` | 设备列表（型号/系统/DO 状态） |
| POST | `/api/device/shell` | 执行 shell（危险命令黑名单拦截） |
| GET | `/api/device/screenshot` | 截图（PNG） |
| GET | `/api/device/precheck` | 六项就绪检查 |
| POST | `/api/device/wipe-enterprise` | 仅擦除企业数据 |
| GET | `/api/policy/list` | 策略列表（按设备平台标注是否可用） |
| POST | `/api/policy/distribute` | 下发策略（强制平台校验） |

## 几个刻意的设计

**擦除类型不接受参数。** 后台的擦除类型取值为 `25=全部数据 / 26=仅企业数据 / 27=保留用户数据 / 28=擦除用户数据`。
工具只实现「仅企业数据」，且把 `26` 写在服务端常量里，接口层没有类型字段——
即使前端被篡改、以后有人改代码，也无法通过这个接口发出 `25`。

**平台校验放在下发之前。** 实测管理台服务端**不校验**策略与设备的平台是否匹配：
把 iOS 策略下发给安卓设备，接口照样返回成功，但设备侧并不会收到（静默失败）。
所以这层校验只能由客户端兜住，否则用户会误以为下发成功。

**规则与模板是外部文件。** 用例改了要重新编译，工具就失去意义。所有规则、模板、报告都在 exe 外部，
现场排障时可以打开 JSON 直接改。

**无设备时跳过而非失败。** 设备类用例依赖真机，在没有设备的机器上应当「跳过」，
否则每次回归都一片红，容易让人忽略真正的失败。
