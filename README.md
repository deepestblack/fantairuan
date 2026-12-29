# 饭太软（TVMax 插件）

> 作者：Deep Black · GitHub：[@deepestblack](https://github.com/deepestblack)

饭太软是运行在 TVMax 中的 WASM 插件，提供 22 个独立点播源和一个 TVBox M3U
直播源。插件以 `wasip1/wasm` 模块执行，所有网络请求都通过 TVMax Host 的
Capability 通道发出，不直接访问网络或文件系统。

## 功能

- 22 个独立点播源，按各站点实际可用接口声明首页、分类、搜索、详情、播放线路与解析能力
- TVBox 配置中的 M3U 直播源，支持频道目录与线路解析
- 每个源独立配置 Cookie、请求超时与 User-Agent
- 支持 B 站弹幕与网盘分享链接聚合
- 仓库自带构建所需的插件 SDK、协议类型与 Schema，可独立编译与测试

## 支持源

| 源 | 能力 |
| --- | --- |
| 👽 玩偶哥哥┃4K弹幕 | 首页、分类、搜索、详情 |
| 🌞 光影┃不卡 | 首页、分类、搜索、详情、播放线路、播放解析 |
| 🌟 立播┃不卡 | 首页、分类、搜索、详情、播放线路、播放解析 |
| 👀 瓜子┃不卡 | 首页、分类、搜索、详情、播放线路、播放解析 |
| 🍄 比特┃不卡 | 首页、分类、搜索、详情 |
| 🥜 花生┃不卡 | 首页、分类、搜索、详情、播放线路、播放解析 |
| 🍓 糯米┃秒播 | 首页、分类、详情、播放线路、播放解析 |
| 💮 文采┃秒播 | 首页、分类、搜索、详情、播放线路、播放解析 |
| 🧀 奶酪┃秒播 | 首页、分类、搜索、详情、播放线路、播放解析 |
| 📺 热播┃多线 | 首页、分类、搜索、详情、播放线路、播放解析 |
| ☁️ 风云┃多线 | 首页、分类、搜索、详情、播放线路、播放解析 |
| 🏝 皮蛋┃多线 | 首页、分类、搜索、详情、播放线路、播放解析 |
| 🐱 韩迷┃外剧 | 首页、分类、搜索、详情 |
| 🦊 粤迷┃港剧 | 首页、分类、详情、播放线路、播放解析 |
| 🅱 哔哔合集┃弹幕 | 首页、搜索、详情、播放线路、播放解析 |
| 🎈 盘搜┃四盘 | 搜索、详情 |
| 🦋 易搜┃四盘 | 搜索、详情 |
| 🐌 盘她┃夸父 | 搜索、详情 |
| 🐞 盘他┃嘟嘟 | 搜索、详情 |
| 💡 聚剧┃四盘 | 首页、分类、搜索、详情 |
| 🐯 虎牙┃直播 | 首页、分类、搜索、详情、播放线路、播放解析 |
| 🐟 斗鱼┃直播 | 首页、分类、搜索、详情、播放线路、播放解析 |
| 饭太软直播 | 直播目录、直播线路解析（M3U） |

## 安装

1. 从 [Releases](https://github.com/deepestblack/fantairuan/releases) 下载
   `fantairuan-<version>.zip`。
2. 在 TVMax 的「设置 → 插件」中选择「从文件安装 / 更新」，选中下载的 zip。
3. 启用插件后，按需在源的配置里填写 Cookie、超时或 User-Agent。

## 配置项

点播源通用配置：

| 字段 | 说明 |
| --- | --- |
| `cookie` | 需要登录或人机验证的源使用，例如 B 站登录 Cookie、Cloudflare `cf_clearance`；作为 secret 保存 |
| `timeout_ms` | 单次上游请求超时，默认 `15000`，范围 `1000`–`60000` |
| `user_agent` | 覆盖请求 User-Agent |

直播源配置：

| 字段 | 说明 |
| --- | --- |
| `config_url` | TVBox 配置地址，用于读取 `lives` 直播列表 |
| `timeout_ms` | 单次上游请求超时 |
| `user_agent` | 覆盖请求 User-Agent |

## 构建

需要 Go 1.26 或更新版本。

```bash
./scripts/build.sh
```

产物位于 `dist/`：

- `dist/plugin.wasm`：`wasip1/wasm` 插件模块
- `dist/manifest.json`：回填了 `sha256` 与 `size` 的插件清单
- `dist/fantairuan-<version>.zip`：可直接在 TVMax 安装的插件包

手动构建等价的命令：

```bash
GOOS=wasip1 GOARCH=wasm CGO_ENABLED=0 \
  go build -buildmode=c-shared -trimpath -buildvcs=false -o plugin.wasm .
```

修改代码后请同步更新 `manifest.json` 中 `files[].sha256` 与 `size`。

## 测试

```bash
go test ./...
```

测试覆盖各源的接口解析、播放链路解析、Cookie/挑战重试、能力声明与
Manifest/Schema 一致性校验，不依赖真实站点。

## 仓库结构

| 路径 | 说明 |
| --- | --- |
| `*.go` | 插件入口与各点播/直播源实现 |
| `manifest.json` | TVMax 插件清单与源定义 |
| `scripts/build.sh` | 构建 WASM 并打包发布文件 |
| `sdk/` | TVMax 插件 SDK（随仓库附带，便于独立构建） |
| `generated/go/` | 由 Schema 生成的协议与领域类型 |
| `internal/`、`schemas/`、`examples/` | 协议校验、一致性测试与 Schema 夹具 |

## 免责声明

本项目仅提供来源适配与解析代码，不存储、不分发任何影视内容；所有内容均来自
第三方站点。请确保你有权访问相关内容，并自行承担使用风险。

## License

[MIT](LICENSE)
