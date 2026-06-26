import { Navigate, Outlet, Route, Routes, useLocation } from 'react-router-dom'

import { useAuth } from '../auth/auth-context'
import { AppShell } from '../layout/AppShell'
import { AuditPage } from '../pages/AuditPage'
import { CreateWorkspacePage } from '../pages/CreateWorkspacePage'
import { DashboardPage } from '../pages/DashboardPage'
import { DiscoveryPage } from '../pages/DiscoveryPage'
import { LoginPage } from '../pages/LoginPage'
import { SettingsPage } from '../pages/SettingsPage'
import { TemplatesPage } from '../pages/TemplatesPage'
import { VolumesPage } from '../pages/VolumesPage'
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

export function AppRouter() {
  return (
    <Routes>
      <Route element={<LoginPage />} path="/login" />
      <Route element={<RequireAuth />}>
        <Route element={<DashboardPage />} index />
        <Route element={<WorkspacesPage />} path="/workspaces" />
        <Route element={<CreateWorkspacePage />} path="/workspaces/new" />
        <Route element={<WorkspaceDetailPage />} path="/workspaces/:namespace/:name" />
        <Route element={<TemplatesPage />} path="/templates" />
        <Route element={<VolumesPage />} path="/volumes" />
        <Route element={<DiscoveryPage />} path="/discovery" />
        <Route element={<AuditPage />} path="/audit" />
        <Route element={<SettingsPage />} path="/settings" />
      </Route>
      <Route element={<Navigate replace to="/" />} path="*" />
    </Routes>
  )
}
