package server

import "net/http"

// sessionExpiredPage is what an end user sees when their desktop link is no
// longer valid.
//
// It deliberately says nothing about the console and links nowhere: people
// handed a desktop link are not administrators, and bouncing them to the admin
// login would both confuse them and expose a surface they have no business
// seeing. Self-contained markup so it renders even though the proxy never
// reaches a workspace.
const sessionExpiredPage = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>访问已过期</title>
<style>
 :root { color-scheme: light dark }
 body { margin:0; min-height:100vh; display:flex; align-items:center; justify-content:center;
        font:16px/1.6 -apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC","Microsoft YaHei",sans-serif;
        background:#f6f7f9; color:#1f2328 }
 main { max-width:32rem; padding:2.5rem; text-align:center }
 h1 { margin:0 0 .75rem; font-size:1.5rem; font-weight:600 }
 p { margin:.5rem 0; color:#57606a }
 .hint { margin-top:1.5rem; font-size:.875rem; color:#8c959f }
 @media (prefers-color-scheme: dark) {
   body { background:#0d1117; color:#e6edf3 }
   p { color:#9198a1 } .hint { color:#6e7681 }
 }
</style>
</head>
<body>
<main>
  <h1>访问已过期</h1>
  <p>这个桌面的访问链接已经失效。</p>
  <p>请向管理员重新获取一条访问链接。</p>
  <p class="hint">Access link expired — please request a new one.</p>
</main>
</body>
</html>
`

func writeSessionExpiredPage(writer http.ResponseWriter) {
	writer.Header().Set("Content-Type", "text/html; charset=utf-8")
	writer.WriteHeader(http.StatusForbidden)
	_, _ = writer.Write([]byte(sessionExpiredPage))
}
