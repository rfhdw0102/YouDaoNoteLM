import { Outlet } from 'react-router-dom';
import { motion } from 'framer-motion';
import AuthStory from '../components/auth/AuthStory';

/**
 * 登录 / 注册 / 找回密码的左右分栏：
 * 左侧品牌叙事 + 可交互资料证据预览；右侧表单。
 * 1280px 以上 1440 桌面左右分栏；窄屏与移动端改为上下堆叠（品牌叙事在上）。
 */
export default function AuthLayout() {
  return (
    <div className="rd auth-shell min-h-screen grid grid-cols-1 xl:grid-cols-[minmax(0,1.1fr)_minmax(0,0.9fr)] bg-rd-sheet text-rd-ink">
      <AuthStory />
      <section className="grid place-items-center border-t border-rd-line px-5 py-10 sm:px-9 lg:py-12 xl:border-t-0">
        <motion.div
          initial={{ opacity: 0, y: 12 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: 0.3, ease: [0.22, 1, 0.36, 1] }}
          className="w-full max-w-[360px]"
        >
          <Outlet />
        </motion.div>
      </section>
    </div>
  );
}
