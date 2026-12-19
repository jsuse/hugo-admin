# Agent 导入 API（机器客户端写入 Markdown）

面向自动化客户端（agent、脚本）的 Markdown 投递通道：无需接入文件系统，
用 JSON 即可把文章写入 Hugo 内容目录。**需要已登录的管理会话**。

## 鉴权

机器鉴权的 Bearer token 通道已移除（设置页「API 访问」卡片、
`/api/settings/api-token*` 端点与环境变量 `API_TOKEN` 均已下线）。
所有 `/api/*` 端点只接受浏览器登录后的会话 cookie，未登录一律 401，
携带 `Authorization: Bearer ...` 头同样 401。自动化脚本需先调用
`POST /api/auth/login` 并在后续请求中复用返回的 `session` cookie。

## 导入文章：POST /api/article/import

`Content-Type: application/json` 时进入 JSON 模式（浏览器 UI 的 multipart
上传不受影响，两者共用同一路径与导入语义）。

### 请求

```bash
# 1. 登录，保存会话 cookie
curl -c cookies.txt -X POST https://<host>/api/auth/login \
  -H "Content-Type: application/json" \
  -d '{"username": "<管理员>", "password": "<密码>"}'

# 2. 带 cookie 导入
curl -b cookies.txt -X POST https://<host>/api/article/import \
  -H "Content-Type: application/json" \
  -d '{
    "filename": "my-note.md",
    "content": "---\ntitle: 我的文章\ntags: [agent]\n---\n\n正文……",
    "draft": true
  }'
```

| 字段 | 类型 | 默认 | 说明 |
|------|------|------|------|
| `content` | string | 必填 | Markdown 全文，可自带 YAML/TOML frontmatter |
| `filename` | string | `import.md` | 仅用于扩展名校验与标题派生兜底，须为 `.md`/`.markdown` |
| `title` | string | 自动派生 | 显式标题；缺省依次取 frontmatter `title` → 首个 `# ` 标题 → 文件名 |
| `draft` | bool | `true` | 草稿位；`false` 直接进入已发布状态 |
| `generate_frontmatter` | bool | `false` | AI 补全 description/tags/categories（需要已配置 AI Key） |
| `generate_cover` | bool | `false` | AI 生成封面（需要 `OPENROUTER_API_KEY`，后台异步，SSE 事件 `article_import.*`） |

> JSON 模式的 AI 开关默认**关闭**——与浏览器 multipart 模式（默认开启）不同，
> 让自动化集成行为可预测、无隐性外部依赖。

### 响应

```json
{
  "success": true,
  "path": "post/2026-10-23-my-note/index.md",
  "title": "我的文章",
  "warnings": [],
  "cover_pending": false,
  "event_scope": ""
}
```

### 语义约定

- 文章写入 `content/post/<日期>-<slug>/index.md`（page bundle），目录唯一、
  **永不覆盖**既有文章；重名自动追加随机后缀。
- 导入会重建 frontmatter：已有字段（title/date/description/categories/tags/cover）
  保留，`date` 缺省为当前东八区时间，`categories`/`tags` 缺省补空数组。
- `draft: false` 导入即发布 Hugo 语义的已发布文章（`draft` 字段为 false）。

### 更新已有文章

导入只负责创建。更新请组合使用：

```bash
# 1. 读当前内容与 mtime
curl -b cookies.txt -X POST https://<host>/api/file/read-with-frontmatter \
  -H "Content-Type: application/json" \
  -d '{"path": "post/2026-10-23-my-note/index.md"}'

# 2. 带 expected_mtime 保存（乐观锁；冲突返回 409 与远端内容）
curl -b cookies.txt -X POST https://<host>/api/file/save \
  -H "Content-Type: application/json" \
  -d '{"path": "post/2026-10-23-my-note/index.md", "content": "……", "expected_mtime": 1730000000}'
```

## 典型 agent 工作流

```python
import requests

BASE = "https://hugo-admin.example.com"
s = requests.Session()
s.post(f"{BASE}/api/auth/login", json={"username": "<管理员>", "password": "<密码>"})

r = s.post(f"{BASE}/api/article/import", json={
    "content": md_text,          # agent 生成的 Markdown
    "title": "每周汇总",
    "draft": True,               # 人工审核后再发布
})
path = r.json()["path"]          # 后续可用 /api/file/save 更新
```

## 安全注意事项

- 会话 cookie 与管理员等权，仅建议在可信内网/部署边界内使用；
  公网部署务必走 HTTPS。
- 会话有效期 31 天，退出登录或修改密码后旧 cookie 在到期前仍可能有效；
  自动化用完请调用 `POST /api/auth/logout` 并丢弃 cookie。
