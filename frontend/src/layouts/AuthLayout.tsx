import { Outlet } from 'react-router-dom';
import { motion } from 'framer-motion';
import AuthStory from '../components/auth/AuthStory';
import AuroraBackground from '../components/auth/AuroraBackground';

/**
 * 登录 / 注册 / 找回密码的左右分栏：
 * 左侧品牌叙事 + 可交互资料证据预览；右侧无卡片极光表单。
 * 1280px 以上 1440 桌面左右分栏；窄屏与移动端改为上下堆叠（品牌叙事在上）。
 */
export default function AuthLayout() {
  return (
    <div className="rd auth-shell relative grid min-h-screen grid-cols-1 overflow-hidden bg-rd-canvas text-rd-ink xl:grid-cols-[minmax(0,1.1fr)_minmax(0,0.9fr)]">
      <AuroraBackground />
      <AuthStory />
      <section className="auth-form-side relative z-10 grid place-items-center border-t border-rd-line px-5 py-10 sm:px-9 xl:border-t-0">
        <div className="auth-form-glow pointer-events-none absolute" aria-hidden="true" />
        <motion.div
          initial={{ opacity: 0, y: 12 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: 0.3, ease: [0.22, 1, 0.36, 1] }}
          className="relative z-10 w-full max-w-[400px]"
        >
          <Outlet />
        </motion.div>
        <footer className="auth-page-footer auth-muted absolute bottom-5 left-5 right-5 z-10 text-[10.5px] sm:bottom-6 sm:left-9 sm:right-9 xl:left-auto xl:right-12 xl:text-right">
          © 2026 YoudaoNoteLM <span aria-hidden="true">·</span>{' '}
          <a href="#help" className="auth-link transition-colors hover:text-rd-blue">帮助中心</a>{' '}
          <span aria-hidden="true">·</span>{' '}
          <a href="#language" className="auth-link transition-colors hover:text-rd-blue">简体中文</a>
        </footer>
      </section>
    </div>
  );
}
