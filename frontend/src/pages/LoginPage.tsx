import { useState } from 'react';
import { useNavigate, Link, useSearchParams } from 'react-router-dom';
import { motion } from 'framer-motion';
import { Mail, Lock, AlertTriangle, ShieldAlert, ShieldCheck, Link2, Download, BookOpen, ArrowRight } from 'lucide-react';
import { useAuthStore } from '../stores/useAuthStore';
import { getErrorMessage } from '../utils/error';
import Button from '../components/ui/Button';
import Input from '../components/ui/Input';
import SliderCaptcha from '../components/ui/SliderCaptcha';

type AuthErrorKind = 'none' | 'invalid' | 'disabled' | 'timeout';

function classifyError(err: unknown): AuthErrorKind {
  const error = err as {
    response?: { status?: number; data?: { message?: unknown } };
    code?: unknown;
    message?: unknown;
  };
  const status = error?.response?.status;
  const message = String(error?.response?.data?.message || error?.message || '');
  if (status === 403 || /禁用|disabled/i.test(message)) return 'disabled';
  if (error?.code === 'ECONNABORTED' || status === 408 || status === 504 || /timeout|超时/i.test(message)) return 'timeout';
  return 'invalid';
}

export default function LoginPage() {
  const navigate = useNavigate();
  const { login } = useAuthStore();
  const [searchParams] = useSearchParams();
  const accountDisabled = searchParams.get('reason') === 'disabled';
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string>(accountDisabled ? '' : '');
  const [errorKind, setErrorKind] = useState<AuthErrorKind>(accountDisabled ? 'disabled' : 'none');
  const [showCaptcha, setShowCaptcha] = useState(false);

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (!email || !password) {
      setError('请填写邮箱和密码');
      setErrorKind('invalid');
      return;
    }
    setError('');
    setErrorKind('none');
    setShowCaptcha(true);
  };

  const handleCaptchaVerified = async (captchaId: string, captchaX: number) => {
    setShowCaptcha(false);
    setLoading(true);
    setError('');
    setErrorKind('none');
    try {
      await login(email, password, captchaId, captchaX);
      navigate('/');
    } catch (err) {
      const kind = classifyError(err);
      setErrorKind(kind);
      setError(
        kind === 'disabled'
          ? '账号已被禁用。如有疑问，请联系管理员。'
          : kind === 'timeout'
            ? '登录请求超时。网络响应超过 10 秒。请检查网络后重试。'
            : getErrorMessage(err, '邮箱或密码不正确。请检查后重试。')
      );
    } finally {
      setLoading(false);
    }
  };

  return (
    <div>
      <header className="auth-head mb-7">
        <div className="mb-[18px] flex items-center gap-3">
          <span className="flex h-[38px] w-[38px] flex-none items-center justify-center rounded-[12px] bg-rd-blue text-white shadow-[0_2px_10px_rgba(26,115,232,0.3)]" aria-hidden="true">
            <BookOpen size={19} />
          </span>
          <span className="secure-pill auth-muted ml-auto inline-flex h-6 items-center gap-1.5 rounded-full border border-rd-line bg-rd-sheet/10 px-2 text-[10.5px] backdrop-blur-[10px]">
            <ShieldCheck size={12} aria-hidden="true" />
            安全登录
          </span>
        </div>
        <h1 className="mb-1.5 font-display text-[28px] font-semibold leading-tight tracking-[-0.025em] text-rd-ink">欢迎回来</h1>
        <p className="text-[14px] text-rd-ink-2">登录你的 YoudaoNoteLM 账户</p>
      </header>

      <form onSubmit={handleSubmit} className="space-y-[18px]">
        <div>
          <label htmlFor="email" className="mb-[7px] block text-[13px] font-medium text-rd-ink-2">邮箱</label>
          <Input id="email" type="email" placeholder="you@example.com" icon={<Mail size={16} />}
            className="auth-input"
            autoComplete="username"
            value={email} onChange={(e) => { setEmail(e.target.value); if (errorKind === 'invalid') { setError(''); setErrorKind('none'); } }} />
        </div>
        <div className="relative">
          <div className="mb-[7px] flex h-[18px] items-center justify-between gap-3">
            <label htmlFor="password" className="text-[13px] font-medium text-rd-ink-2">密码</label>
          </div>
          <Input id="password" type="password" placeholder="输入密码" icon={<Lock size={16} />}
            className="auth-input auth-input-password"
            autoComplete="current-password"
            value={password} onChange={(e) => { setPassword(e.target.value); if (errorKind === 'invalid') { setError(''); setErrorKind('none'); } }} />
          <Link to="/forgot-password" className="auth-link absolute right-0 top-0 text-[11.5px] leading-[18px] transition-colors hover:underline">忘记密码？</Link>
        </div>

        {error && (
          <motion.p
            key={error}
            initial={{ opacity: 0, y: -4 }}
            animate={{ opacity: 1, y: 0 }}
            role="alert"
            className="flex items-start gap-2 text-xs px-3 py-2 rounded-[9px] border bg-rd-danger-soft border-rd-danger/25 text-rd-danger"
          >
            {errorKind === 'disabled' ? <ShieldAlert size={14} className="mt-0.5 flex-shrink-0" /> : <AlertTriangle size={14} className="mt-0.5 flex-shrink-0" />}
            <span className="leading-relaxed">{error}</span>
          </motion.p>
        )}
        {accountDisabled && !error && (
          <p role="alert" className="flex items-start gap-2 text-xs px-3 py-2 rounded-[9px] border bg-rd-danger-soft border-rd-danger/25 text-rd-danger">
            <ShieldAlert size={14} className="mt-0.5 flex-shrink-0" />
            <span>账号已被禁用。如有疑问，请联系管理员。</span>
          </p>
        )}

        <Button type="submit" className="auth-submit group relative w-full" size="lg" loading={loading}>
          <span>登录</span>
          {!loading && <ArrowRight size={16} aria-hidden="true" className="absolute right-4 opacity-90 transition-transform duration-200 group-hover:translate-x-0.5" />}
        </Button>
      </form>

      <div className="auth-foot mt-7 border-t border-rd-line/70 pt-[22px] text-center">
        <p className="mb-2.5 text-[12.5px] text-rd-ink-2">
          还没有账户？ <Link to="/register" className="auth-link font-semibold transition-colors hover:underline">立即注册</Link>
        </p>
        <p className="auth-muted text-[10.5px] leading-[1.7]">
          登录即表示你同意 <a href="#terms" className="auth-link underline underline-offset-2 transition-colors hover:text-rd-blue">服务条款</a> 与 <a href="#privacy" className="auth-link underline underline-offset-2 transition-colors hover:text-rd-blue">隐私政策</a>
        </p>
      </div>

      <div className="auth-muted mt-[26px] flex flex-wrap items-center justify-center gap-x-3.5 gap-y-2 text-[10.5px]">
        <span className="inline-flex items-center gap-1.5"><ShieldCheck size={12} aria-hidden="true" />私有知识库</span>
        <span aria-hidden="true" className="h-[3px] w-[3px] rounded-full bg-rd-line-strong" />
        <span className="inline-flex items-center gap-1.5"><Link2 size={12} aria-hidden="true" />引用可追溯</span>
        <span aria-hidden="true" className="h-[3px] w-[3px] rounded-full bg-rd-line-strong" />
        <span className="inline-flex items-center gap-1.5"><Download size={12} aria-hidden="true" />随时导出</span>
      </div>

      <SliderCaptcha open={showCaptcha} onClose={() => setShowCaptcha(false)} onVerified={handleCaptchaVerified} />
    </div>
  );
}
