import { Outlet, useNavigate } from 'react-router-dom';
import { motion } from 'framer-motion';
import { BookOpen } from 'lucide-react';

/**
 * 登录 / 注册 / 找回密码的桌面端左右分栏：
 * 左侧品牌叙事 + 资料卡证据预览；右侧表单。
 * 仅做 1440 桌面；窗口收窄时仅收缩，不做移动端降级。
 */
export default function AuthLayout() {
  const navigate = useNavigate();

  return (
    <div className="rd min-h-screen grid grid-cols-[1.05fr_0.95fr] bg-rd-sheet text-rd-ink">
      {/* Story side */}
      <section className="relative overflow-hidden bg-rd-rail px-12 py-10 flex flex-col justify-center">
        <div
          className="pointer-events-none absolute -right-40 -top-40 w-[420px] h-[420px] rounded-full"
          style={{ background: 'radial-gradient(circle, color-mix(in srgb, var(--color-brand) 16%, transparent), transparent 68%)' }}
        />

        <button
          onClick={() => navigate('/')}
          className="relative flex items-center gap-2.5 mb-9 w-fit cursor-pointer"
          aria-label="回到首页"
        >
          <span className="w-7 h-7 rounded-[9px] bg-rd-blue text-white flex items-center justify-center">
            <BookOpen size={16} />
          </span>
          <span className="font-display text-base font-bold text-rd-ink">YoudaoNoteLM</span>
        </button>

        <h1 className="relative font-display text-[34px] leading-[1.22] tracking-[-0.03em] font-bold text-rd-ink mb-3">
          让资料成为<br />可对话的知识。
        </h1>
        <p className="relative text-sm text-rd-ink-2 max-w-[38ch] mb-7">
          把 PDF、网页与笔记放在一起，让每个回答都能回到原文。
        </p>

        {/* 资料卡证据预览 */}
        <div className="relative h-[154px] max-w-[360px]">
          {[
            { title: 'product-spec.md', body: '新用户激活流程过长，是留存下降的主因。', cite: '1', style: 'left-0 top-0 -rotate-2' },
            { title: 'data-report.xlsx', body: '付费转化漏斗在第 3 步出现明显断点。', cite: '2', style: 'left-[38px] top-[48px] rotate-[1.5deg]' },
            { title: 'YoudaoNoteLM', body: '基于 3 个来源整理出 5 个可执行建议。', cite: '', style: 'left-[12px] top-[98px] -rotate-1' },
          ].map((n) => (
            <div
              key={n.title}
              className={`absolute w-[250px] bg-rd-sheet border border-rd-line rounded-[13px] px-[15px] py-[13px] text-[11.5px] text-rd-ink-2 shadow-[var(--rd-shadow)] ${n.style}`}
            >
              <b className="block text-rd-ink text-xs mb-0.5">{n.title}</b>
              {n.body}
              {n.cite && (
                <span className="inline-grid place-items-center min-w-[18px] h-[18px] px-1 ml-1 rounded-[5px] bg-rd-blue-soft text-rd-blue font-mono text-[9.5px] font-semibold align-[1px]">
                  {n.cite}
                </span>
              )}
            </div>
          ))}
        </div>
      </section>

      {/* Form side */}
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
