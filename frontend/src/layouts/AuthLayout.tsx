import { Outlet } from 'react-router-dom';
import { motion } from 'framer-motion';
import AuthStory from '../components/auth/AuthStory';

/**
 * 登录 / 注册 / 找回密码的桌面端左右分栏：
 * 左侧品牌叙事 + 资料卡证据预览；右侧表单。
 * 仅做 1440 桌面；窗口收窄时仅收缩，不做移动端降级。
 */
export default function AuthLayout() {
  return (
    <div className="rd min-h-screen grid grid-cols-[1.05fr_0.95fr] bg-rd-sheet text-rd-ink">
      <AuthStory />
      <section className="grid place-items-center px-9 py-9">
        <motion.div
          initial={{ opacity: 0, y: 12 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: 0.3, ease: [0.22, 1, 0.36, 1] }}
          className="w-full max-w-[350px]"
        >
          <Outlet />
        </motion.div>
      </section>
    </div>
  );
}
