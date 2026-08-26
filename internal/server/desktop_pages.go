package server

import (
	"fmt"
	"net/http"
)

// desktopNoticePage is the shell for everything an end user is told about their
// desktop.
//
// Whoever holds a desktop link is not an operator: they cannot read a JSON
// error body, they have no console to check, and telling them to "contact the
// administrator" is only useful when there is genuinely nothing they can do. So
// every notice states what happened, whether it fixes itself, and what to do
// next — in that order, in plain language. Self-contained markup, because these
// render precisely when the workspace could not be reached.
const desktopNoticePage = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
%s<title>%s</title>
<style>
 :root { color-scheme: light dark }
 body { margin:0; min-height:100vh; display:flex; align-items:center; justify-content:center;
        font:16px/1.6 -apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC","Microsoft YaHei",sans-serif;
        background:#f6f7f9; color:#1f2328 }
 main { max-width:32rem; padding:2.5rem; text-align:center }
 h1 { margin:0 0 .75rem; font-size:1.5rem; font-weight:600 }
 p { margin:.5rem 0; color:#57606a }
 button { margin-top:1.25rem; padding:.6rem 1.4rem; font-size:1rem; border-radius:6px;
          border:1px solid #d0d7de; background:#fff; color:#1f2328; cursor:pointer }
 button:hover { background:#f3f4f6 }
 code { background:#eaeef2; padding:.1rem .35rem; border-radius:4px; font-size:.9em }
 .hint { margin-top:1.5rem; font-size:.875rem; color:#8c959f }
 @media (prefers-color-scheme: dark) {
   body { background:#0d1117; color:#e6edf3 }
   p { color:#9198a1 } .hint { color:#6e7681 } code { background:#21262d }
   button { background:#21262d; border-color:#30363d; color:#e6edf3 }
   button:hover { background:#30363d }
 }
</style>
</head>
<body>
<main>
  <h1>%s</h1>
  %s
  %s
  <p class="hint">%s</p>
</main>
</body>
</html>
`

type desktopNotice struct {
	title string
	// body is pre-rendered HTML paragraphs.
	body string
	hint string
	// refreshSeconds renders a meta refresh when the condition clears on its
	// own. Zero means the page waits for the reader instead.
	refreshSeconds int
	// reloadButton offers a manual retry, for conditions a person resolves.
	reloadButton bool
	status       int
}

func writeDesktopNotice(writer http.ResponseWriter, notice desktopNotice) {
	refresh := ""
	if notice.refreshSeconds > 0 {
		refresh = fmt.Sprintf(
			"<meta http-equiv=\"refresh\" content=\"%d\">\n",
			notice.refreshSeconds,
		)
		writer.Header().Set("Retry-After", fmt.Sprint(notice.refreshSeconds))
	}
	button := ""
	if notice.reloadButton {
		button = `<button onclick="location.reload()">重新连接</button>`
	}
	setNoStore(writer)
	writer.Header().Set("Content-Type", "text/html; charset=utf-8")
	writer.WriteHeader(notice.status)
	_, _ = fmt.Fprintf(
		writer,
		desktopNoticePage,
		refresh,
		notice.title,
		notice.title,
		notice.body,
		button,
		notice.hint,
	)
}

// desktopStartingNotice covers a workspace that exists but is not serving yet,
// which is normal right after it is created or restarted. It retries on its own
// because the condition genuinely clears without anyone doing anything.
func writeDesktopStartingPage(writer http.ResponseWriter) {
	writeDesktopNotice(writer, desktopNotice{
		title:          "桌面正在启动",
		body:           "<p>这个桌面正在准备中，通常需要十几秒。</p><p>本页面会自动重试，请稍候。</p>",
		hint:           "Desktop is starting — this page retries automatically.",
		refreshSeconds: 10,
		status:         http.StatusConflict,
	})
}

// writeDesktopUnreachablePage covers a workspace the proxy could not reach.
// Unlike a stopped desktop this may need someone to look at it, so it offers a
// manual retry rather than spinning on its own indefinitely.
func writeDesktopUnreachablePage(writer http.ResponseWriter) {
	writeDesktopNotice(writer, desktopNotice{
		title:        "暂时无法连接桌面",
		body:         "<p>桌面服务暂时没有响应。</p><p>请稍等片刻后重新连接；如果多次都不行，请联系管理员。</p>",
		hint:         "Desktop unreachable — try again shortly.",
		reloadButton: true,
		status:       http.StatusBadGateway,
	})
}

// writeDesktopMissingPage covers a workspace that no longer exists. Nothing the
// visitor does will bring it back, so it offers no retry.
func writeDesktopMissingPage(writer http.ResponseWriter) {
	writeDesktopNotice(writer, desktopNotice{
		title:  "桌面不存在",
		body:   "<p>这个桌面已经被删除，或者链接指向的地址不正确。</p><p>请向管理员索取新的访问链接。</p>",
		hint:   "Desktop not found — please request a new link.",
		status: http.StatusNotFound,
	})
}

// writeDesktopLinkRequiredPage covers a desktop URL opened without a grant.
//
// Distinct from the expiry page on purpose, and for a reason that cost real
// time: the console used to show each workspace's /desktop/ address, so that
// address got copied and forwarded constantly. The recipient was then told
// their access had expired, which sent everyone — including the operator —
// looking at link lifetimes instead of at the fact that no link had been
// issued to them at all.
func writeDesktopLinkRequiredPage(writer http.ResponseWriter) {
	writeDesktopNotice(writer, desktopNotice{
		title:  "需要用访问链接打开",
		body:   "<p>这个地址不能直接打开，需要管理员发给你的专属访问链接。</p><p>链接形如 <code>/d/…?t=…</code>，打开一次之后就能正常使用。</p>",
		hint:   "This address needs a personal access link.",
		status: http.StatusForbidden,
	})
}
