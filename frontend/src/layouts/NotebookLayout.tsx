import { Outlet, useNavigate, useLocation } from 'react-router-dom';
import { motion } from 'framer-motion';
import {
  BookOpen, Settings, User, LogOut, Sun, Moon, Shield,
} from 'lucide-react';
import { useEffect, useState } from 'react';
import { useAuthStore } from '../stores/useAuthStore';
import { useThemeStore } from '../stores/useThemeStore';
import { cn } from '../utils/cn';
import AvatarImg from '../components/ui/AvatarImg';

/** 顶栏主导航（管理入口只出现在头像菜单，不进入普通导航） */
const MAIN_NAV = [
  { label: '首页', to: '/', match: (p: string) => p === '/' || p.startsWith('/notebook') },
  { label: '设置', to: '/settings', match: (p: string) => p.startsWith('/settings') },
  { label: '个人中心', to: '/profile', match: (p: string) => p.startsWith('/profile') },
];

export default function NotebookLayout() {
  const navigate = useNavigate();
  const location = useLocation();
  const { user, logout } = useAuthStore();
  const { theme, toggleTheme } = useThemeStore();

  const [showUserMenu, setShowUserMenu] = useState(false);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setShowUserMenu(false);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);

  const initial = user?.nickname?.[0] || user?.email?.[0]?.toUpperCase() || '我';
  // 个人中心维持旧版：仅全局顶栏继承新外壳，页面体不挂 .rd
  const isProfile = location.pathname.startsWith('/profile');

  return (
    <div className={cn('h-screen flex flex-col bg-rd-canvas text-rd-ink', isProfile && 'rd')}>
      {/* Top bar */}
      <header className="h-[60px] flex items-center gap-4 px-5 flex-shrink-0 z-30 bg-rd-sheet/[0.92] backdrop-blur-[12px] border-b border-rd-line">
        <button
          onClick={() => navigate('/')}
          className="flex items-center gap-2.5 flex-shrink-0 cursor-pointer"
        >
          <span className="w-7 h-7 rounded-[9px] bg-rd-blue text-white flex items-center justify-center shadow-[0_4px_10px_rgba(26,115,232,0.22)]">
            <BookOpen size={16} />
          </span>
          <span className="font-display text-base font-bold text-rd-ink whitespace-nowrap">
            YoudaoNoteLM
          </span>
        </button>

        <nav className="flex items-center gap-0.5" aria-label="主导航">
          {MAIN_NAV.map((item) => {
            const active = item.match(location.pathname);
            return (
              <button
                key={item.to}
                onClick={() => navigate(item.to)}
                aria-current={active ? 'page' : undefined}
                className={cn(
                  'h-[34px] px-3 rounded-lg text-[13px] whitespace-nowrap cursor-pointer transition-colors',
                  active
                    ? 'bg-rd-blue-soft text-rd-blue font-semibold'
                    : 'text-rd-ink-2 hover:bg-rd-hover hover:text-rd-ink'
                )}
              >
                {item.label}
              </button>
            );
          })}
        </nav>

        <div className="ml-auto flex items-center gap-1">
          <button
            onClick={toggleTheme}
            className="w-[34px] h-[34px] rounded-lg flex items-center justify-center text-rd-ink-2 hover:bg-rd-hover hover:text-rd-ink transition-colors cursor-pointer"
            title={theme === 'dark' ? '切换亮色模式' : '切换深色模式'}
            aria-label="切换主题"
          >
            {theme === 'dark' ? <Sun size={17} /> : <Moon size={17} />}
          </button>

          <div className="relative">
            <button
              onClick={() => setShowUserMenu(!showUserMenu)}
              className="w-8 h-8 rounded-full bg-rd-blue-soft text-rd-blue flex items-center justify-center text-xs font-bold border border-rd-blue/25 overflow-hidden cursor-pointer"
              aria-label="账户菜单"
            >
              {user?.avatar ? (
                <AvatarImg
                  src={user.avatar}
                  className="w-full h-full object-cover"
                  fallback={<span>{initial}</span>}
                />
              ) : (
                <span>{initial}</span>
              )}
            </button>

            {showUserMenu && (
              <>
                <div className="fixed inset-0 z-40" onClick={() => setShowUserMenu(false)} />
                <motion.div
                  initial={{ opacity: 0, y: -4 }}
                  animate={{ opacity: 1, y: 0 }}
                  className="absolute right-0 top-full mt-2 w-52 bg-rd-sheet border border-rd-line rounded-[14px] shadow-[var(--rd-shadow)] z-50 py-1.5 overflow-hidden"
                >
                  <div className="px-4 py-2 border-b border-rd-line">
                    <p className="text-sm font-medium text-rd-ink truncate">{user?.nickname}</p>
                    <p className="text-xs text-rd-muted truncate">{user?.email}</p>
                    {user?.role === 'admin' && (
                      <span className="inline-block mt-1 px-2 py-0.5 text-[11px] bg-rd-warning-soft text-rd-warning rounded-full">
                        管理员
                      </span>
                    )}
                  </div>
                  <button
                    onClick={() => { navigate('/profile'); setShowUserMenu(false); }}
                    className="w-full flex items-center gap-2.5 px-4 py-2 text-sm text-rd-ink-2 hover:text-rd-ink hover:bg-rd-hover transition-colors cursor-pointer"
                  >
                    <User size={14} /> 个人中心
                  </button>
                  <button
                    onClick={() => { navigate('/settings'); setShowUserMenu(false); }}
                    className="w-full flex items-center gap-2.5 px-4 py-2 text-sm text-rd-ink-2 hover:text-rd-ink hover:bg-rd-hover transition-colors cursor-pointer"
                  >
                    <Settings size={14} /> 设置
                  </button>
                  {user?.role === 'admin' && (
                    <button
                      onClick={() => { navigate('/admin'); setShowUserMenu(false); }}
                      className="w-full flex items-center gap-2.5 px-4 py-2 text-sm text-rd-warning hover:bg-rd-warning-soft transition-colors cursor-pointer"
                    >
                      <Shield size={14} /> 后台管理
                    </button>
                  )}
                  <div className="border-t border-rd-line mt-1 pt-1">
                    <button
                      onClick={async () => {
                        setShowUserMenu(false);
                        await logout();
                        // logout 已清除 isAuthenticated，路由守卫会自动跳转到 /login
                      }}
                      className="w-full flex items-center gap-2.5 px-4 py-2 text-sm text-rd-danger hover:bg-rd-danger-soft transition-colors cursor-pointer"
                    >
                      <LogOut size={14} /> 退出登录
                    </button>
                  </div>
                </motion.div>
              </>
            )}
          </div>
        </div>
      </header>

      <main className="flex-1 overflow-hidden">
        <Outlet />
      </main>
    </div>
  );
}
