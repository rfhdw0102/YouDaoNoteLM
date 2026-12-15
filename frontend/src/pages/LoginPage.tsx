import { useState } from 'react';
import { useNavigate, Link, useSearchParams } from 'react-router-dom';
import { motion } from 'framer-motion';
import { Mail, Lock, AlertTriangle, ShieldAlert } from 'lucide-react';
import { useAuthStore } from '../stores/useAuthStore';
import { getErrorMessage } from '../utils/error';
import Button from '../components/ui/Button';
import Input from '../components/ui/Input';
import SliderCaptcha from '../components/ui/SliderCaptcha';

type AuthErrorKind = 'none' | 'invalid' | 'disabled' | 'timeout';

function classifyError(err: any): AuthErrorKind {
  const status = err?.response?.status;
  const message = String(err?.response?.data?.message || err?.message || '');
  if (status === 403 || /禁用|disabled/i.test(message)) return 'disabled';
  if (err?.code === 'ECONNABORTED' || status === 408 || status === 504 || /timeout|超时/i.test(message)) return 'timeout';
  return 'invalid';
}

export default function LoginPage() {
  const navigate = useNavigate();
  const { login } = useAuthStore();
  const [searchParams] = useSearchParams();
  const accountDisabled = searchParams.get('reason') === 'disabled';
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [showPassword, setShowPassword] = useState(false);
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
    } catch (err: any) {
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
      <h2 className="font-display text-[25px] tracking-[-0.02em] font-bold text-rd-ink mb-1">欢迎回来</h2>
      <p className="text-[13px] text-rd-muted mb-5">登录你的 YoudaoNoteLM 账户</p>

      <form onSubmit={handleSubmit} className="space-y-4">
        <Input label="邮箱" type="email" placeholder="you@example.com" icon={<Mail size={16} />}
          autoComplete="username"
          value={email} onChange={(e) => { setEmail(e.target.value); if (errorKind === 'invalid') { setError(''); setErrorKind('none'); } }} />
        <div className="relative">
          <Input label="密码" type={showPassword ? 'text' : 'password'} placeholder="输入密码" icon={<Lock size={16} />}
            autoComplete="current-password"
            value={password} onChange={(e) => { setPassword(e.target.value); if (errorKind === 'invalid') { setError(''); setErrorKind('none'); } }} />
          <button type="button" onClick={() => setShowPassword(!showPassword)}
            className="absolute right-3 top-[34px] text-rd-muted hover:text-rd-ink transition-colors cursor-pointer text-[11.5px]">
            {showPassword ? '隐藏' : '显示'}
          </button>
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

        <div className="flex justify-end -mt-1">
          <Link to="/forgot-password" className="text-[11.5px] text-rd-blue hover:underline transition-colors">忘记密码？</Link>
        </div>

        <Button type="submit" className="w-full" size="lg" loading={loading}>登录</Button>
      </form>

      <p className="text-center text-xs text-rd-muted mt-5">
        还没有账户？ <Link to="/register" className="text-rd-blue font-semibold hover:underline transition-colors">立即注册</Link>
      </p>

      <SliderCaptcha open={showCaptcha} onClose={() => setShowCaptcha(false)} onVerified={handleCaptchaVerified} />
    </div>
  );
}
