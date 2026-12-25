import { useState } from 'react';
import { useNavigate, Link } from 'react-router-dom';
import { motion } from 'framer-motion';
import { Mail, Lock, Shield, AlertTriangle, CheckCircle2 } from 'lucide-react';
import { useAuthStore } from '../stores/useAuthStore';
import { getErrorMessage } from '../utils/error';
import Button from '../components/ui/Button';
import Input from '../components/ui/Input';

export default function RegisterPage() {
  const navigate = useNavigate();
  const { register, sendCode } = useAuthStore();
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [code, setCode] = useState('');
  const [loading, setLoading] = useState(false);
  const [sendingCode, setSendingCode] = useState(false);
  const [error, setError] = useState('');
  const [success, setSuccess] = useState('');
  const [countdown, setCountdown] = useState(0);

  const handleSendCode = async () => {
    if (!email || countdown > 0) return;
    setError('');
    setSendingCode(true);
    try {
      const retryAfter = await sendCode(email, 'register');
      setCountdown(retryAfter || 60);
      const timer = setInterval(() => {
        setCountdown((prev) => {
          if (prev <= 1) { clearInterval(timer); return 0; }
          return prev - 1;
        });
      }, 1000);
    } catch (err) {
      setError(getErrorMessage(err, '发送验证码失败'));
    } finally {
      setSendingCode(false);
    }
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!email || !password || !confirmPassword || !code) {
      setError('请填写所有必填项');
      return;
    }
    if (password !== confirmPassword) {
      setError('两次密码输入不一致');
      return;
    }
    if (password.length < 8) {
      setError('密码长度至少 8 位');
      return;
    }
    setLoading(true);
    setError('');
    try {
      await register(email, password, confirmPassword, code);
      setSuccess('注册成功，即将跳转登录页...');
      setTimeout(() => navigate('/login'), 1500);
    } catch (err) {
      setError(getErrorMessage(err, '注册失败，请重试'));
    } finally {
      setLoading(false);
    }
  };

  return (
    <div>
      <h2 className="font-display text-[25px] tracking-[-0.02em] font-bold text-rd-ink mb-1">创建账户</h2>
      <p className="text-[13px] text-rd-muted mb-5">开始构建你的研究桌面</p>

      <form onSubmit={handleSubmit} className="space-y-4">
        <Input label="邮箱" type="email" placeholder="you@example.com" icon={<Mail size={16} />}
          className="auth-input"
          autoComplete="email"
          value={email} onChange={(e) => setEmail(e.target.value)} />

        <div className="flex gap-2 items-start">
          <div className="flex-1 min-w-0">
            <Input label="验证码" placeholder="6 位验证码" icon={<Shield size={16} />}
              className="auth-input"
              autoComplete="one-time-code"
              value={code} onChange={(e) => setCode(e.target.value)} />
          </div>
          <div className="flex items-end h-10 mt-[22px]">
            <Button type="button" variant="secondary" onClick={handleSendCode}
              disabled={!email || countdown > 0} loading={sendingCode} className="h-10 whitespace-nowrap">
              {countdown > 0 ? `${countdown}s` : '获取验证码'}
            </Button>
          </div>
        </div>

        <Input label="密码" type="password" placeholder="至少 8 位，包含字母和数字" icon={<Lock size={16} />}
          className="auth-input auth-input-password"
          autoComplete="new-password"
          value={password} onChange={(e) => setPassword(e.target.value)} />

        <Input label="确认密码" type="password" placeholder="再次输入密码" icon={<Lock size={16} />}
          className="auth-input auth-input-password"
          autoComplete="new-password"
          value={confirmPassword} onChange={(e) => setConfirmPassword(e.target.value)} />

        {error && (
          <motion.p initial={{ opacity: 0, y: -4 }} animate={{ opacity: 1, y: 0 }} role="alert"
            className="flex items-start gap-2 text-xs text-rd-danger bg-rd-danger-soft px-3 py-2 rounded-[9px] border border-rd-danger/25">
            <AlertTriangle size={14} className="mt-0.5 flex-shrink-0" /><span>{error}</span>
          </motion.p>
        )}
        {success && (
          <motion.p initial={{ opacity: 0, y: -4 }} animate={{ opacity: 1, y: 0 }} role="status"
            className="flex items-start gap-2 text-xs text-rd-success bg-rd-success-soft px-3 py-2 rounded-[9px] border border-rd-success/25">
            <CheckCircle2 size={14} className="mt-0.5 flex-shrink-0" /><span>{success}</span>
          </motion.p>
        )}

        <Button type="submit" className="w-full" size="lg" loading={loading}>注册</Button>
      </form>

      <p className="text-center text-xs text-rd-muted mt-5">
        已有账户？ <Link to="/login" className="text-rd-blue font-semibold hover:underline transition-colors">立即登录</Link>
      </p>
    </div>
  );
}
