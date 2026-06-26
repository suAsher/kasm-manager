import { Navigate, Outlet, Route, Routes, useLocation } from 'react-router-dom'

import { useAuth } from '../auth/auth-context'
import { AppShell } from '../layout/AppShell'
import { DashboardPage } from '../pages/DashboardPage'
import { CreateWorkspacePage } from '../pages/CreateWorkspacePage'
import { LoginPage } from '../pages/LoginPage'
import { WorkspaceDetailPage } from '../pages/WorkspaceDetailPage'
import { WorkspacesPage } from '../pages/WorkspacesPage'

function RequireAuth() {
  const auth = useAuth()
  const location = useLocation()

  if (auth.status === 'loading') {
    return (
      <main className="center-panel" role="status">
        正在验证管理员会话…
      </main>
    )
  }
  if (auth.status !== 'authenticated') {
    return <Navigate replace state={{ from: location }} to="/login" />
  }
  return (
    <AppShell>
      <Outlet />
    </AppShell>
  )
}

function PlaceholderPage({ title }: { title: string }) {
  return (
    <section className="page-stack">
      <div>
        <p className="eyebrow">管理</p>
        <h1>{title}</h1>
        <p className="muted">页面骨架已就绪，后续任务会接入具体表格和操作。</p>
      </div>
      <div className="empty-state">暂无数据</div>
    </section>
  )
}

export function AppRouter() {
  return (
    <Routes>
      <Route element={<LoginPage />} path="/login" />
      <Route element={<RequireAuth />}>
        <Route element={<DashboardPage />} index />
        <Route element={<WorkspacesPage />} path="/workspaces" />
        <Route element={<CreateWorkspacePage />} path="/workspaces/new" />
        <Route element={<WorkspaceDetailPage />} path="/workspaces/:namespace/:name" />
        <Route element={<PlaceholderPage title="镜像模板" />} path="/templates" />
        <Route element={<PlaceholderPage title="持久化卷" />} path="/volumes" />
        <Route element={<PlaceholderPage title="发现与接管" />} path="/discovery" />
        <Route element={<PlaceholderPage title="审计日志" />} path="/audit" />
        <Route element={<PlaceholderPage title="平台设置" />} path="/settings" />
      </Route>
      <Route element={<Navigate replace to="/" />} path="*" />
    </Routes>
  )
}
