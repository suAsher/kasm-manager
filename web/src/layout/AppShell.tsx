import {
  ClipboardList,
  Database,
  LayoutDashboard,
  LogOut,
  Monitor,
  Search,
  Settings,
  ShieldCheck,
  Tag,
} from 'lucide-react'
import { NavLink, useNavigate } from 'react-router-dom'

import { NodeAlertBanner } from '../components/NodeAlertBanner'
import { useAuth } from '../auth/auth-context'

const navigation = [
  { icon: LayoutDashboard, label: '集群概览', to: '/' },
  { icon: Monitor, label: '工作区', to: '/workspaces' },
  { icon: Tag, label: '镜像模板', to: '/templates' },
  { icon: Database, label: '持久化卷', to: '/volumes' },
  { icon: Search, label: '发现与接管', to: '/discovery' },
  { icon: ClipboardList, label: '审计日志', to: '/audit' },
  { icon: Settings, label: '平台设置', to: '/settings' },
]

export function AppShell({ children }: { children: React.ReactNode }) {
  const auth = useAuth()
  const navigate = useNavigate()

  async function handleLogout() {
    await auth.logout()
    navigate('/login', { replace: true })
  }

  return (
    <div className="app-shell">
      <aside className="sidebar" aria-label="主导航">
        <div className="brand">
          <ShieldCheck aria-hidden="true" size={24} />
          <div>
            <strong>Kasm Manager</strong>
            <span>VKE Console</span>
          </div>
        </div>
        <nav className="nav-list">
          {navigation.map((item) => (
            <NavLink
              className={({ isActive }) => (isActive ? 'nav-link active' : 'nav-link')}
              end={item.to === '/'}
              key={item.to}
              to={item.to}
            >
              <item.icon aria-hidden="true" size={18} />
              {item.label}
            </NavLink>
          ))}
        </nav>
      </aside>
      <div className="content-frame">
        <header className="topbar">
          <div>
            <span className="topbar-label">Cluster</span>
            <strong>全局 Kasm 资源</strong>
          </div>
          <div className="admin-menu">
            <span>{auth.user?.username ?? 'admin'}</span>
            <button className="ghost-button" onClick={handleLogout} type="button">
              <LogOut aria-hidden="true" size={16} />
              退出
            </button>
          </div>
        </header>
        <main className="page">
          <NodeAlertBanner />
          {children}
        </main>
      </div>
    </div>
  )
}
