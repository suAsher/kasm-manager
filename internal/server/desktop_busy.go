package server

import (
	"fmt"
	"net/http"
	"time"
)

// desktopBusyPage is what a second visitor sees when someone else is already on
// the desktop.
//
// It states when the seat frees itself so that nobody is left guessing whether
// to keep retrying, and it says nothing about who is on the other end: the
// portal has no user identities to reveal and the holder is only ever an opaque
// per-browser token.
const desktopBusyPage = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta http-equiv="refresh" content="%d">
<title>桌面正在使用中</title>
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
  <h1>桌面正在使用中</h1>
  <p>这个桌面已经有人在使用，同一时间只能有一个人连接。</p>
  <p>如果刚才是你自己断开的，%d 秒后会自动释放，本页面会自动重试。</p>
  <p class="hint">Desktop in use — this page retries automatically.</p>
</main>
</body>
</html>
`

// desktopBusyRetrySeconds bounds how long the page waits before reloading. It
// tracks the lease lifetime so a visitor who was displaced by their own stale
// connection is let back in on the first retry after it expires.
func desktopBusyRetrySeconds(freesIn time.Duration) int {
	seconds := int(freesIn.Seconds()) + 1
	if seconds < 5 {
		seconds = 5
	}
	if seconds > 120 {
		seconds = 120
	}
	return seconds
}

func writeDesktopBusyPage(writer http.ResponseWriter, freesIn time.Duration) {
	retry := desktopBusyRetrySeconds(freesIn)
	setNoStore(writer)
	writer.Header().Set("Retry-After", fmt.Sprint(retry))
	writer.Header().Set("Content-Type", "text/html; charset=utf-8")
	writer.WriteHeader(http.StatusConflict)
	_, _ = fmt.Fprintf(writer, desktopBusyPage, retry, retry)
}
