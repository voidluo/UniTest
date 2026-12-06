# UniTest

面向 MDM / UEM 管理台的自动化测试工具。Windows 桌面程序，界面基于内嵌 WebView2，
**用例、模板、报告全部是外部文件，改完即生效，不需要重新编译**。

支持两条测试通道：

- **API 通道** — 直连管理台接口，验证登录、设备、用户、策略、应用、日志、报表等业务域
- **设备通道** — 通过 ADB 连接真机，验证客户端安装、DO 提权、策略下发后的实际生效情况

> 界面设计稿见 `design/mockup.html`，用浏览器直接打开即可预览（纯静态，无真实数据）。

---

## 特性

| 能力 | 说明 |
|---|---|
| 规则即 JSON | 新增/修改用例只改 `rules/*.json`，点「重载规则」立即生效 |
| 模板体系 | 把「执行模式 + 测试域 + 自动化策略」存成模板，一键复用，落盘为 `templates/*.json` |
| 设备就绪检查 | 连接 → 客户端已装 → DO 已提权 → 后台已注册 → 已绑定用户，一条链判定卡在哪步 |
| 策略下发 | 从平台读取策略，按设备平台（Android / iOS / HarmonyOS / Windows / macOS）过滤，不匹配的禁止下发 |
| 企业数据擦除 | 只做「仅擦除企业数据」，擦除类型在服务端硬编码，从代码层面排除误发「恢复出厂」 |
| 报告导出 | 零依赖生成 xlsx（表头冻结、失败行标红、状态列可筛选） |
| 内置 platform-tools | adb 随程序打包，首次运行自动释放，无需安装 Android SDK |

## 快速开始

### 使用现成的可执行文件

1. 把 `UniTest.exe` 与 `rules/` 目录放在同一层
2. 双击运行
3. 顶栏「连接配置」填写管理台地址、租户、账号、密码 → 保存 → 点「测试连接」确认连通
4. 下拉选择模板（或自行配置）→ 点 ▶ 运行 → 完成后可「导出 Excel」

`templates/`、`reports/` 目录会在首次运行时自动创建，不需要预先准备。

### 从源码构建

```bash
# 依赖：Go 1.25+
go build -trimpath -ldflags="-s -w" -o dist/UniTest.exe ./cmd/utest-ui
```

运行时需要 [WebView2 Runtime](https://go.microsoft.com/fwlink/p/?LinkId=2124703)（Windows 11 及较新的 Windows 10 已内置）。

调试时可固定端口：

```bash
UNITEST_PORT=17870 ./dist/UniTest.exe
```

## 目录结构

```
cmd/utest-ui/            桌面程序入口
  main.go                  窗口创建、本地服务启动
  server.go                HTTP 路由与接口
  app.go                   运行时状态、域与用例筛选
  exec.go                  用例执行（串行 + 暂停/停止）
  device.go                ADB 通道、设备列表、shell、截图
  precheck.go              设备就绪检查链
  policy.go                策略列表、平台校验、下发
  wipe.go                  企业数据擦除（类型硬编码）
  templates.go             模板读写
  xlsx.go                  零依赖 xlsx 导出
  config.go / crypto_*.go  连接配置持久化（Windows DPAPI 加密）
  web/                     内嵌前端（HTML + JS）

internal/
  adbx/                    ADB 封装（定位/释放 platform-tools、设备信息采集）
  mdm/                     管理台 API 客户端（登录、鉴权、请求）
  rules/                   规则引擎（解析、执行、断言）

rules/                    用例规则（JSON，可自由增删）
templates/                自定义模板（运行时生成）
reports/                  导出的测试报告（运行时生成）
design/mockup.html        界面设计稿
web_tests/                真实浏览器验证脚本
```

## 连接配置

配置保存在 `%APPDATA%\UniTest\config.json`，密码使用 Windows DPAPI 加密（仅当前用户可解密），
接口不会回传明文或密文，只返回「是否已保存」。

也可以用环境变量覆盖，不写盘：`UNITEST_BASE_URL`、`UNITEST_TENANT`、`UNITEST_USERNAME`、`UNITEST_PASSWORD`。

## 用例规则

用例写在 `rules/*.json`，一个文件一个业务域：

```json
{
  "domain": "device",
  "title": "设备",
  "cases": [
    {
      "id": "DEV-01",
      "name": "设备列表可获取",
      "level": "P0",
      "steps": [{
        "request": { "method": "GET", "path": "/mdm/devices", "query": { "limit": "10" } },
        "assert": [
          { "path": "total", "op": "gt", "value": 0, "msg": "设备总数为 0" }
        ]
      }]
    }
  ]
}
```

支持 HTTP 与设备两种步骤、变量传递、破坏性用例标记与失败兜底清理。
完整语法见 [docs/rules-syntax.md](docs/rules-syntax.md)。

## 设备测试

1. 工具条「设备」打开设备面板，用 USB 连接手机并开启「USB 调试」
2. 面板会显示设备列表、DO 激活状态，并自动跑六项就绪检查
3. 「管控策略」区块从平台读取策略，勾选后下发（平台不匹配的项会置灰不可选）
4. 「仅擦除企业数据」需要就绪检查全部通过才能点击，且要求输入设备序列号二次确认

> 擦除会解除 DO 并清除企业数据（**不会恢复出厂、个人数据保留**），执行后设备需要重新激活。

## 开发

架构、技术选型、接口清单见 [docs/architecture.md](docs/architecture.md)。
管理台接口探测记录见 [docs/mdm-api-notes.md](docs/mdm-api-notes.md)。

验证方式：`web_tests/` 下的脚本用真实 Chromium 驱动界面，挂 `pageerror` / `console` /
`requestfailed` / HTTP 4xx-5xx 四类钩子，并配可判定的断言（非空、数值一致等），避免「只截图不断言」的假绿。

```bash
python web_tests/verify_app.py      # 界面与交互回归
```

## 注意事项

- 工具会**真实调用**管理台接口，部分用例会产生写操作（新建/删除测试账号、下发策略、擦除数据）
- 标记 `destructive` 的用例受「跳过破坏性用例」开关保护，建议在共享环境保持开启
- 设备类用例在无设备时状态为「跳过」而非失败，不会污染结果统计
- 请只在你有授权的测试环境中使用

## License

内部工具，未附开源许可证。
